package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return errors.New("missing command")
	}

	switch args[0] {
	case "edit":
		return runEdit(args[1:])
	case "transpose":
		return runTranspose(args[1:])
	case "cut":
		return runCut(args[1:])
	case "medley":
		return runMedley(args[1:])
	case "fix":
		return runFix(args[1:])
	case "trim":
		return runTrim(args[1:])
	case "fade":
		return runFade(args[1:])
	case "reverse":
		return runReverse(args[1:])
	case "volume":
		return runVolume(args[1:])
	case "clean":
		return runClean(args[1:])
	case "help", "-h", "--help":
		printUsage()
		return nil
	default:
		printUsage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `MidiTool - standalone MIDI command-line utilities

Commands:
	  edit                  edit velocity, volume, or track names
	  transpose             transpose notes or scale velocity/volume
	  cut                   extract a time range to a new MIDI file
	  medley                join songs into a sequential medley
	  fix                   validate, normalize, repair EOT, extract RMID
	  trim                  remove trailing silence
	  fade                  fade the MIDI song in or out
	  reverse               reverse note/event order
	  volume                normalize channel volume
	  clean                 remove empty MIDI tracks

	Run "MidiTool.exe <command> --help" for command options.`)
}

func runEdit(args []string) error {
	fs := flag.NewFlagSet("edit", flag.ContinueOnError)
	velocity := fs.Int("velocity", -1, "set positive note-on velocities (1-127)")
	volume := fs.Int("volume", -1, "set/add MIDI channel volume CC7 (0-127)")
	velocityChannelsText := fs.String("velocity-channels", "", "channels for velocity: list, ranges, or all existing channels")
	volumeChannelsText := fs.String("volume-channels", "", "channels for volume: list, ranges, or all existing channels")
	channelsText := fs.String("channels", "", "legacy alias for --velocity-channels")
	velocityMapText := fs.String("velocity-map", "", "per-channel velocities, e.g. 1=127,2=90")
	volumeMapText := fs.String("volume-map", "", "per-channel volumes, e.g. 1=127,2=90")
	var trackNames trackNameAssignments
	fs.Var(&trackNames, "rename-track", "rename a MIDI track: repeat as --rename-track 1=Melody")
	fs.Var(&trackNames, "track-name", "alias for --rename-track")
	outputPath := fs.String("output", "", "write to this output path (requires one input; default overwrites input)")
	fs.StringVar(outputPath, "o", "", "alias for --output")
	inPlace := fs.Bool("in-place", false, "replace each input file")
	force := fs.Bool("force", false, "overwrite an existing output path")
	suffix := fs.String("suffix", "", "write copies using this filename suffix instead of overwriting inputs")
	if err := fs.Parse(args); err != nil {
		return err
	}
	editOptions, err := parseMIDIEditOptions(*velocity, *volume, *velocityChannelsText, *volumeChannelsText, *channelsText, *velocityMapText, *volumeMapText)
	if err != nil {
		return err
	}
	if !hasMIDIEdit(editOptions) && len(trackNames) == 0 {
		return errors.New("specify an edit or at least one --rename-track")
	}
	if *inPlace && *force {
		return errors.New("--force is not needed with --in-place")
	}
	if *outputPath != "" && *suffix != "" {
		return errors.New("use either --output or --suffix, not both")
	}
	if *inPlace && (*outputPath != "" || *suffix != "") {
		return errors.New("--in-place cannot be combined with --output or --suffix")
	}
	if *suffix == "" || strings.ContainsAny(*suffix, `/\`) {
		if *suffix != "" {
			return errors.New("--suffix must be a filename suffix, not a path")
		}
	}

	inputs, err := expandInputs(fs.Args())
	if err != nil {
		return err
	}
	if *outputPath != "" && len(inputs) != 1 {
		return errors.New("--output requires exactly one input file")
	}

	type editJob struct {
		path string
		data []byte
	}
	jobs := make([]editJob, 0, len(inputs))
	destinations := make(map[string]bool)
	for _, input := range inputs {
		midi, err := readMIDIFile(input)
		if err != nil {
			return fmt.Errorf("%s: %w", input, err)
		}
		if hasMIDIEdit(editOptions) {
			if err := editMIDI(midi, editOptions); err != nil {
				return fmt.Errorf("%s: %w", input, err)
			}
		}
		if err := renameMIDITracks(midi, trackNames); err != nil {
			return fmt.Errorf("%s: %w", input, err)
		}
		data, err := writeMIDI(midi)
		if err != nil {
			return fmt.Errorf("%s: %w", input, err)
		}

		output := input
		writeInPlace := *inPlace || (*outputPath == "" && *suffix == "")
		if *outputPath != "" {
			output = *outputPath
		} else if !writeInPlace {
			ext := filepath.Ext(input)
			output = strings.TrimSuffix(input, ext) + *suffix + ext
		}
		key, err := filepath.Abs(output)
		if err != nil {
			return err
		}
		key = strings.ToLower(filepath.Clean(key))
		if destinations[key] {
			return fmt.Errorf("multiple inputs resolve to the same output: %s", output)
		}
		destinations[key] = true
		if !writeInPlace && !*force {
			if _, err := os.Stat(output); err == nil {
				return fmt.Errorf("output already exists: %s (use --force to overwrite)", output)
			} else if !os.IsNotExist(err) {
				return fmt.Errorf("cannot check output %s: %w", output, err)
			}
		}
		jobs = append(jobs, editJob{path: output, data: data})
	}

	for _, job := range jobs {
		if err := writeFileAtomically(job.path, job.data); err != nil {
			return fmt.Errorf("writing %s: %w", job.path, err)
		}
		fmt.Println(job.path)
	}
	return nil
}

type trackNameAssignment struct {
	Track int
	Name  string
}

type trackNameAssignments []trackNameAssignment

func (assignments *trackNameAssignments) String() string {
	return fmt.Sprint([]trackNameAssignment(*assignments))
}

func (assignments *trackNameAssignments) Set(value string) error {
	parts := strings.SplitN(value, "=", 2)
	if len(parts) != 2 {
		return fmt.Errorf("invalid track name %q (use track=name)", value)
	}
	track, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || track < 1 {
		return fmt.Errorf("invalid track number %q (use 1 or greater)", parts[0])
	}
	if parts[1] == "" {
		return errors.New("track name must not be empty")
	}
	for _, assignment := range *assignments {
		if assignment.Track == track {
			return fmt.Errorf("track %d is assigned more than once", track)
		}
	}
	*assignments = append(*assignments, trackNameAssignment{Track: track, Name: parts[1]})
	return nil
}

func runMedley(args []string) error {
	fs := flag.NewFlagSet("medley", flag.ContinueOnError)
	output := fs.String("o", "", "output MIDI filename")
	gap := fs.Float64("gap", 0, "silence between songs, in seconds")
	velocity := fs.Int("velocity", -1, "set positive note-on velocities (0-127)")
	volume := fs.Int("volume", -1, "set/add MIDI channel volume CC7 (0-127)")
	velocityChannelsText := fs.String("velocity-channels", "", "channels for velocity: list, ranges, or all existing channels")
	volumeChannelsText := fs.String("volume-channels", "", "channels for volume: list, ranges, or all existing channels")
	channelsText := fs.String("channels", "", "legacy alias for --velocity-channels")
	velocityMapText := fs.String("velocity-map", "", "per-channel velocities, e.g. 1=127,2=90")
	volumeMapText := fs.String("volume-map", "", "per-channel volumes, e.g. 1=127,2=90")
	force := fs.Bool("force", false, "overwrite the output file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *output == "" {
		return errors.New("specify an output with -o")
	}
	if *gap < 0 || *gap > 86400 {
		return errors.New("--gap must be between 0 and 86400 seconds")
	}
	editOptions, err := parseMIDIEditOptions(*velocity, *volume, *velocityChannelsText, *volumeChannelsText, *channelsText, *velocityMapText, *volumeMapText)
	if err != nil {
		return err
	}
	inputs, err := expandInputs(fs.Args())
	if err != nil {
		return err
	}
	if len(inputs) < 2 {
		return errors.New("a medley requires at least two input MIDI files")
	}
	outputAbs, err := filepath.Abs(*output)
	if err != nil {
		return err
	}
	for _, input := range inputs {
		inputAbs, err := filepath.Abs(input)
		if err != nil {
			return err
		}
		if strings.EqualFold(filepath.Clean(inputAbs), filepath.Clean(outputAbs)) {
			return errors.New("medley output must not overwrite an input file")
		}
	}
	if !*force {
		if _, err := os.Stat(*output); err == nil {
			return fmt.Errorf("output already exists: %s (use --force to overwrite)", *output)
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("cannot check output %s: %w", *output, err)
		}
	}

	songs := make([]*MIDI, 0, len(inputs))
	for _, input := range inputs {
		midi, err := readMIDIFile(input)
		if err != nil {
			return fmt.Errorf("%s: %w", input, err)
		}
		if hasMIDIEdit(editOptions) {
			if err := editMIDI(midi, editOptions); err != nil {
				return fmt.Errorf("%s: %w", input, err)
			}
		}
		songs = append(songs, midi)
	}

	joined, err := joinMedley(songs, *gap)
	if err != nil {
		return err
	}
	data, err := writeMIDI(joined)
	if err != nil {
		return err
	}
	if err := writeFileAtomically(*output, data); err != nil {
		return fmt.Errorf("writing %s: %w", *output, err)
	}
	fmt.Println(*output)
	return nil
}

func parseChannelSet(value string) (map[int]bool, error) {
	if value == "" {
		return nil, nil
	}
	if strings.EqualFold(strings.TrimSpace(value), "all") {
		return nil, nil
	}
	result := make(map[int]bool)
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		parts := strings.Split(item, "-")
		if len(parts) == 1 {
			channel, err := parseChannelNumber(item)
			if err != nil {
				return nil, err
			}
			result[channel-1] = true
			continue
		}
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid MIDI channel range %q (use e.g. 1-4)", item)
		}
		first, err := parseChannelNumber(strings.TrimSpace(parts[0]))
		if err != nil {
			return nil, err
		}
		last, err := parseChannelNumber(strings.TrimSpace(parts[1]))
		if err != nil {
			return nil, err
		}
		if first > last {
			return nil, fmt.Errorf("invalid MIDI channel range %q (start must not exceed end)", item)
		}
		for channel := first; channel <= last; channel++ {
			result[channel-1] = true
		}
	}
	if len(result) == 0 {
		return nil, errors.New("channel list must contain at least one MIDI channel")
	}
	return result, nil
}

func parseChannelNumber(value string) (int, error) {
	channel, err := strconv.Atoi(value)
	if err != nil || channel < 1 || channel > 16 {
		return 0, fmt.Errorf("invalid MIDI channel %q (use 1-16)", value)
	}
	return channel, nil
}

func parseChannelValueMap(value string, minimum int, label string) (map[int]byte, error) {
	result := make(map[int]byte)
	if strings.TrimSpace(value) == "" {
		return result, nil
	}
	for _, entry := range strings.Split(value, ",") {
		parts := strings.SplitN(strings.TrimSpace(entry), "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid %s entry %q (use channel=value)", label, entry)
		}
		channel, err := parseChannelNumber(strings.TrimSpace(parts[0]))
		if err != nil {
			return nil, err
		}
		level, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || level < minimum || level > 127 {
			return nil, fmt.Errorf("invalid %s value in %q (use %d-127)", label, entry, minimum)
		}
		if _, exists := result[channel-1]; exists {
			return nil, fmt.Errorf("duplicate %s channel %d", label, channel)
		}
		result[channel-1] = byte(level)
	}
	return result, nil
}

func parseMIDIEditOptions(velocity, volume int, velocityChannelsText, volumeChannelsText, legacyChannelsText, velocityMapText, volumeMapText string) (MIDIEditOptions, error) {
	if velocity < -1 || velocity > 127 || volume < -1 || volume > 127 {
		return MIDIEditOptions{}, errors.New("velocity and volume values must be between 0 and 127")
	}
	if velocity == 0 {
		return MIDIEditOptions{}, errors.New("velocity must be between 1 and 127; zero means note-off in MIDI")
	}
	if legacyChannelsText != "" && velocityChannelsText != "" {
		return MIDIEditOptions{}, errors.New("use either --channels or --velocity-channels, not both")
	}
	if legacyChannelsText != "" {
		velocityChannelsText = legacyChannelsText
	}

	options := MIDIEditOptions{Velocity: velocity, Volume: volume}
	var err error
	options.VelocityChannels, err = parseChannelSet(velocityChannelsText)
	if err != nil {
		return MIDIEditOptions{}, fmt.Errorf("--velocity-channels: %w", err)
	}
	options.VolumeChannels, err = parseChannelSet(volumeChannelsText)
	if err != nil {
		return MIDIEditOptions{}, fmt.Errorf("--volume-channels: %w", err)
	}
	options.VelocityByChannel, err = parseChannelValueMap(velocityMapText, 1, "velocity-map")
	if err != nil {
		return MIDIEditOptions{}, err
	}
	options.VolumeByChannel, err = parseChannelValueMap(volumeMapText, 0, "volume-map")
	if err != nil {
		return MIDIEditOptions{}, err
	}
	if velocity == -1 && len(options.VelocityByChannel) == 0 && (velocityChannelsText != "" || legacyChannelsText != "") {
		return MIDIEditOptions{}, errors.New("velocity channel selection requires --velocity or --velocity-map")
	}
	if volume == -1 && len(options.VolumeByChannel) == 0 && volumeChannelsText != "" {
		return MIDIEditOptions{}, errors.New("--volume-channels requires --volume or --volume-map")
	}
	if velocity != -1 && velocityChannelsText != "" && strings.EqualFold(strings.TrimSpace(velocityChannelsText), "all") {
		options.VelocityChannels = nil
	}
	if volume != -1 && volumeChannelsText != "" && strings.EqualFold(strings.TrimSpace(volumeChannelsText), "all") {
		options.VolumeChannels = nil
	}
	for channel := range options.VelocityByChannel {
		if options.VelocityChannels != nil && !options.VelocityChannels[channel] {
			return MIDIEditOptions{}, fmt.Errorf("velocity-map channel %d is outside --velocity-channels", channel+1)
		}
	}
	for channel := range options.VolumeByChannel {
		if options.VolumeChannels != nil && !options.VolumeChannels[channel] {
			return MIDIEditOptions{}, fmt.Errorf("volume-map channel %d is outside --volume-channels", channel+1)
		}
	}
	return options, nil
}

func hasMIDIEdit(options MIDIEditOptions) bool {
	return options.Velocity >= 0 || options.Volume >= 0 ||
		len(options.VelocityByChannel) > 0 || len(options.VolumeByChannel) > 0
}

func expandInputs(args []string) ([]string, error) {
	if len(args) == 0 {
		return nil, errors.New("specify at least one MIDI input")
	}
	var result []string
	seen := make(map[string]bool)
	for _, arg := range args {
		matches, err := filepath.Glob(arg)
		if err != nil {
			return nil, fmt.Errorf("invalid input pattern %q: %w", arg, err)
		}
		if len(matches) == 0 {
			if _, err := os.Stat(arg); err != nil {
				return nil, fmt.Errorf("input not found: %s", arg)
			}
			matches = []string{arg}
		}
		for _, match := range matches {
			info, err := os.Stat(match)
			if err != nil {
				return nil, fmt.Errorf("cannot access %s: %w", match, err)
			}
			if info.IsDir() {
				return nil, fmt.Errorf("input is a directory: %s", match)
			}
			abs, err := filepath.Abs(match)
			if err != nil {
				return nil, err
			}
			key := strings.ToLower(filepath.Clean(abs))
			if !seen[key] {
				seen[key] = true
				result = append(result, match)
			}
		}
	}
	return result, nil
}

func writeFileAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".miditool-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}
