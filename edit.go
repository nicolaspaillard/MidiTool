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
