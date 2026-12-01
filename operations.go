package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"math"
	"math/bits"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type midiJob struct {
	path string
	data []byte
}

func processMIDIInputs(args []string, outputPath string, inPlace, force bool, transform func(*MIDI) error) error {
	if inPlace && outputPath != "" {
		return errors.New("--in-place cannot be combined with --output")
	}
	inputs, err := expandInputs(args)
	if err != nil {
		return err
	}
	if outputPath != "" && len(inputs) != 1 {
		return errors.New("--output requires exactly one input file")
	}
	jobs := make([]midiJob, 0, len(inputs))
	destinations := make(map[string]bool)
	for _, input := range inputs {
		midi, err := readMIDIFile(input)
		if err != nil {
			return fmt.Errorf("%s: %w", input, err)
		}
		if err := transform(midi); err != nil {
			return fmt.Errorf("%s: %w", input, err)
		}
		data, err := writeMIDI(midi)
		if err != nil {
			return fmt.Errorf("%s: %w", input, err)
		}
		output := input
		if outputPath != "" {
			output = outputPath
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
		inputAbs, err := filepath.Abs(input)
		if err != nil {
			return err
		}
		sameInput := strings.EqualFold(filepath.Clean(inputAbs), filepath.Clean(key))
		if !sameInput && !force {
			if err := checkOutputPath(output, false); err != nil {
				return err
			}
		}
		jobs = append(jobs, midiJob{path: output, data: data})
	}
	for _, job := range jobs {
		if err := writeFileAtomically(job.path, job.data); err != nil {
			return fmt.Errorf("writing %s: %w", job.path, err)
		}
		fmt.Println(job.path)
	}
	return nil
}

func runTranspose(args []string) error {
	fs := flag.NewFlagSet("transpose", flag.ContinueOnError)
	transpose := fs.Int("transpose", 0, "transpose by semitones")
	transposeChannelsText := fs.String("transpose-channels", "", "channels to transpose: list, ranges, or all existing channels")
	velocityScale := fs.Float64("velocity-scale", 100, "scale positive note velocities by percent")
	volumeScale := fs.Float64("volume-scale", 100, "scale CC7 channel volume by percent")
	velocityChannelsText := fs.String("velocity-channels", "", "channels for velocity scaling: list, ranges, or all existing channels")
	volumeChannelsText := fs.String("volume-channels", "", "channels for volume scaling: list, ranges, or all existing channels")
	channelsText := fs.String("channels", "", "legacy alias for --velocity-channels")
	output := fs.String("output", "", "write to this path (one input only; default overwrites input)")
	fs.StringVar(output, "o", "", "alias for --output")
	inPlace := fs.Bool("in-place", false, "replace input (the default)")
	force := fs.Bool("force", false, "overwrite an existing separate output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *velocityScale < 0 || *velocityScale > 1000 || *volumeScale < 0 || *volumeScale > 1000 {
		return errors.New("scale percentages must be between 0 and 1000")
	}
	if *transpose == 0 && *velocityScale == 100 && *volumeScale == 100 {
		return errors.New("specify a non-default --transpose, --velocity-scale, or --volume-scale")
	}
	if *channelsText != "" && *velocityChannelsText != "" {
		return errors.New("use either --channels or --velocity-channels, not both")
	}
	if *channelsText != "" {
		*velocityChannelsText = *channelsText
	}
	transposeChannels, err := parseChannelSet(*transposeChannelsText)
	if err != nil {
		return fmt.Errorf("--transpose-channels: %w", err)
	}
	if *transpose == 0 && *transposeChannelsText != "" {
		return errors.New("--transpose-channels requires a non-default --transpose")
	}
	velocityChannels, err := parseChannelSet(*velocityChannelsText)
	if err != nil {
		return fmt.Errorf("--velocity-channels: %w", err)
	}
	volumeChannels, err := parseChannelSet(*volumeChannelsText)
	if err != nil {
		return fmt.Errorf("--volume-channels: %w", err)
	}
	if *velocityScale == 100 && *velocityChannelsText != "" {
		return errors.New("--velocity-channels requires a non-default --velocity-scale")
	}
	if *volumeScale == 100 && *volumeChannelsText != "" {
		return errors.New("--volume-channels requires a non-default --volume-scale")
	}
	return processMIDIInputs(fs.Args(), *output, *inPlace, *force, func(m *MIDI) error {
		return transformMIDI(m, *transpose, transposeChannels, *velocityScale, *volumeScale, velocityChannels, volumeChannels)
	})
}

func transformMIDI(m *MIDI, transpose int, transposeChannels map[int]bool, velocityScale, volumeScale float64, velocityChannels, volumeChannels map[int]bool) error {
	if transpose < -127 || transpose > 127 {
		return errors.New("--transpose must be between -127 and 127")
	}
	if math.IsNaN(velocityScale) || math.IsInf(velocityScale, 0) || velocityScale < 0 || velocityScale > 1000 ||
		math.IsNaN(volumeScale) || math.IsInf(volumeScale, 0) || volumeScale < 0 || volumeScale > 1000 {
		return errors.New("scale percentages must be between 0 and 1000")
	}
	usedChannels := make(map[int]bool)
	for _, track := range m.Tracks {
		for _, event := range track.Events {
			if event.Status >= 0x80 && event.Status <= 0xef {
				usedChannels[int(event.Status&0x0f)] = true
			}
		}
	}
	for channel := 0; channel < 16; channel++ {
		if (transposeChannels != nil && transposeChannels[channel] ||
			velocityChannels != nil && velocityChannels[channel] ||
			volumeChannels != nil && volumeChannels[channel]) && !usedChannels[channel] {
			return fmt.Errorf("MIDI channel %d is not present in the file", channel+1)
		}
	}
	for ti := range m.Tracks {
		for ei := range m.Tracks[ti].Events {
			event := &m.Tracks[ti].Events[ei]
			if event.Status < 0x80 || event.Status > 0xef {
				continue
			}
			kind := event.Status & 0xf0
			channel := int(event.Status & 0x0f)
			if (kind == 0x80 || kind == 0x90) && len(event.Data) == 2 {
				if transposeChannels == nil || transposeChannels[channel] {
					key := int(event.Data[0]) + transpose
					if key < 0 || key > 127 {
						return fmt.Errorf("transposition moves MIDI note %d outside the 0-127 range", event.Data[0])
					}
					event.Data[0] = byte(key)
				}
				if kind == 0x90 && event.Data[1] > 0 &&
					(velocityChannels == nil || velocityChannels[channel]) {
					event.Data[1] = scaleMIDIValue(event.Data[1], velocityScale, true)
				}
			}
			if kind == 0xb0 && len(event.Data) == 2 && event.Data[0] == 7 &&
				(volumeChannels == nil || volumeChannels[channel]) {
				event.Data[1] = scaleMIDIValue(event.Data[1], volumeScale, false)
			}
		}
	}
	return nil
}

func scaleMIDIValue(value byte, percent float64, keepPositive bool) byte {
	scaled := int(math.Round(float64(value) * percent / 100))
	if scaled > 127 {
		scaled = 127
	}
	if keepPositive && value > 0 && scaled == 0 {
		scaled = 1
	}
	return byte(scaled)
}

func runCut(args []string) error {
	fs := flag.NewFlagSet("cut", flag.ContinueOnError)
	start := fs.Float64("start", -1, "start time in seconds")
	end := fs.Float64("end", -1, "end time in seconds")
	output := fs.String("output", "", "write to this path (default overwrites input)")
	fs.StringVar(output, "o", "", "alias for --output")
	force := fs.Bool("force", false, "overwrite the output file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *start < 0 || *end <= *start || math.IsNaN(*start) || math.IsNaN(*end) ||
		math.IsInf(*start, 0) || math.IsInf(*end, 0) {
		return errors.New("specify a valid range with --start and --end in seconds")
	}
	if *end > float64(math.MaxUint64)/1_000_000 {
		return errors.New("cut time is too large")
	}
	inputs, err := expandInputs(fs.Args())
	if err != nil {
		return err
	}
	if len(inputs) != 1 {
		return errors.New("cut requires exactly one input file")
	}
	midi, err := readMIDIFile(inputs[0])
	if err != nil {
		return err
	}
	cut, err := cutMIDI(midi, *start, *end)
	if err != nil {
		return err
	}
	data, err := writeMIDI(cut)
	if err != nil {
		return err
	}
	dest := inputs[0]
	if *output != "" {
		dest = *output
	}
	inputAbs, err := filepath.Abs(inputs[0])
	if err != nil {
		return err
	}
	outputAbs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	sameInput := strings.EqualFold(filepath.Clean(inputAbs), filepath.Clean(outputAbs))
	if !sameInput {
		if err := checkOutputPath(dest, *force); err != nil {
			return err
		}
	}
	if err := writeFileAtomically(dest, data); err != nil {
		return err
	}
	fmt.Println(dest)
	return nil
}

func runFix(args []string) error {
	fs := flag.NewFlagSet("fix", flag.ContinueOnError)
	output := fs.String("output", "", "write to this path (one input only; default overwrites input)")
	fs.StringVar(output, "o", "", "alias for --output")
	inPlace := fs.Bool("in-place", false, "replace input (the default)")
	force := fs.Bool("force", false, "overwrite an existing separate output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *inPlace && *output != "" {
		return errors.New("--in-place cannot be combined with --output")
	}
	inputs, err := expandInputs(fs.Args())
	if err != nil {
		return err
	}
	if *output != "" && len(inputs) != 1 {
		return errors.New("--output requires exactly one input file")
	}
	jobs := make([]midiJob, 0, len(inputs))
	destinations := make(map[string]bool)
	for _, input := range inputs {
		midi, _, err := readMIDIAny(input)
		if err != nil {
			return fmt.Errorf("%s: %w", input, err)
		}
		data, err := writeMIDI(midi)
		if err != nil {
			return fmt.Errorf("%s: %w", input, err)
		}
		outputPath := input
		if *output != "" {
			outputPath = *output
		}
		key, err := filepath.Abs(outputPath)
		if err != nil {
			return err
		}
		key = strings.ToLower(filepath.Clean(key))
		if destinations[key] {
			return fmt.Errorf("multiple inputs resolve to the same output: %s", outputPath)
		}
		destinations[key] = true
		inputAbs, err := filepath.Abs(input)
		if err != nil {
			return err
		}
		sameInput := strings.EqualFold(filepath.Clean(inputAbs), filepath.Clean(key))
		if !sameInput && !*force {
			if err := checkOutputPath(outputPath, false); err != nil {
				return err
			}
		}
		jobs = append(jobs, midiJob{path: outputPath, data: data})
	}
	for _, job := range jobs {
		if err := writeFileAtomically(job.path, job.data); err != nil {
			return fmt.Errorf("writing %s: %w", job.path, err)
		}
		fmt.Println(job.path)
	}
	return nil
}

func readMIDIAny(path string) (*MIDI, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, false, err
	}
	if len(data) >= 4 && string(data[:4]) == "RIFF" {
		embedded, err := extractRMID(data)
		if err != nil {
			return nil, true, err
		}
		midi, err := parseMIDI(embedded)
		return midi, true, err
	}
	midi, err := parseMIDI(data)
	return midi, false, err
}

func extractRMID(data []byte) ([]byte, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "RMID" {
		return nil, errors.New("not a RIFF RMID file")
	}
	riffEnd := uint64(8) + uint64(binary.LittleEndian.Uint32(data[4:8]))
	if riffEnd > uint64(len(data)) || riffEnd < 12 {
		return nil, errors.New("invalid RIFF size")
	}
	for pos := uint64(12); pos+8 <= riffEnd; {
		id := string(data[pos : pos+4])
		length := uint64(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		start := pos + 8
		end := start + length
		if end > riffEnd || end > uint64(len(data)) {
			return nil, errors.New("RIFF chunk exceeds file size")
		}
		if id == "data" {
			return append([]byte(nil), data[start:end]...), nil
		}
		pos = end
		if length&1 != 0 {
			pos++
		}
	}
	return nil, errors.New("RIFF RMID contains no data chunk")
}

func runTrim(args []string) error {
	fs := flag.NewFlagSet("trim", flag.ContinueOnError)
	output := fs.String("output", "", "write to this path (one input only; default overwrites input)")
	fs.StringVar(output, "o", "", "alias for --output")
	inPlace := fs.Bool("in-place", false, "replace each input file (default)")
	force := fs.Bool("force", false, "overwrite an existing separate output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return processMIDIInputs(fs.Args(), *output, *inPlace, *force, trimMIDI)
}

func runClean(args []string) error {
	fs := flag.NewFlagSet("clean", flag.ContinueOnError)
	output := fs.String("output", "", "write to this path (one input only; default overwrites input)")
	fs.StringVar(output, "o", "", "alias for --output")
	inPlace := fs.Bool("in-place", false, "replace each input file (default)")
	force := fs.Bool("force", false, "overwrite an existing separate output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return processMIDIInputs(fs.Args(), *output, *inPlace, *force, cleanMIDI)
}

func cleanMIDI(m *MIDI) error {
	kept := make([]Track, 0, len(m.Tracks))
	for _, track := range m.Tracks {
		hasContent := false
		for _, event := range track.Events {
			if event.Status == 0xff && event.MetaType == 0x03 {
				continue
			}
			hasContent = true
			break
		}
		if hasContent {
			kept = append(kept, track)
		}
	}
	if len(kept) == 0 {
		return errors.New("all MIDI tracks are empty; refusing to remove every track")
	}
	m.Tracks = kept
	return nil
}

func trimMIDI(m *MIDI) error {
	for ti := range m.Tracks {
		var last uint64
		for _, event := range m.Tracks[ti].Events {
			if event.Tick > last {
				last = event.Tick
			}
		}
		m.Tracks[ti].EndTick = last
	}
	return nil
}

func runFade(args []string) error {
	fs := flag.NewFlagSet("fade", flag.ContinueOnError)
	direction := fs.String("direction", "out", "fade direction: in or out")
	duration := fs.Float64("duration", -1, "fade duration in seconds")
	output := fs.String("output", "", "write to this path (one input only; default overwrites input)")
	fs.StringVar(output, "o", "", "alias for --output")
	inPlace := fs.Bool("in-place", false, "replace each input file (default)")
	force := fs.Bool("force", false, "overwrite an existing separate output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *direction != "in" && *direction != "out" {
		return errors.New("--direction must be in or out")
	}
	if *duration <= 0 || math.IsNaN(*duration) || math.IsInf(*duration, 0) {
		return errors.New("--duration must be greater than zero seconds")
	}
	return processMIDIInputs(fs.Args(), *output, *inPlace, *force, func(m *MIDI) error {
		return fadeMIDI(m, *direction, *duration)
	})
}

func fadeMIDI(m *MIDI, direction string, durationSeconds float64) error {
	if m.Format == 2 {
		return errors.New("fading MIDI format 2 is not supported")
	}
	tempoMap, err := buildTempoMap(m)
	if err != nil {
		return err
	}
	durationUS, err := midiDurationUS(m, tempoMap)
	if err != nil {
		return err
	}
	fadeUSFloat := durationSeconds * 1_000_000
	if fadeUSFloat > float64(math.MaxUint64) {
		return errors.New("fade duration is too large")
	}
	fadeUS := uint64(math.Round(fadeUSFloat))
	if fadeUS == 0 {
		return errors.New("fade duration is too small")
	}
	for ti := range m.Tracks {
		for ei := range m.Tracks[ti].Events {
			event := &m.Tracks[ti].Events[ei]
			if event.Status&0xf0 != 0x90 || len(event.Data) != 2 || event.Data[1] == 0 {
				continue
			}
			atUS, err := tickToUS(event.Tick, tempoMap, m.Division)
			if err != nil {
				return err
			}
			var progress float64
			if direction == "in" {
				progress = float64(atUS) / float64(fadeUS)
			} else {
				remaining := uint64(0)
				if atUS < durationUS {
					remaining = durationUS - atUS
				}
				progress = float64(remaining) / float64(fadeUS)
			}
			if progress > 1 {
				progress = 1
			}
			event.Data[1] = scaleMIDIValue(event.Data[1], progress*100, true)
		}
	}
	return nil
}

func midiDurationUS(m *MIDI, tempoMap []tempoPoint) (uint64, error) {
	var duration uint64
	for _, track := range m.Tracks {
		endUS, err := tickToUS(track.EndTick, tempoMap, m.Division)
		if err != nil {
			return 0, err
		}
		if endUS > duration {
			duration = endUS
		}
		for _, event := range track.Events {
			atUS, err := tickToUS(event.Tick, tempoMap, m.Division)
			if err != nil {
				return 0, err
			}
			if atUS > duration {
				duration = atUS
			}
		}
	}
	return duration, nil
}

func runReverse(args []string) error {
	fs := flag.NewFlagSet("reverse", flag.ContinueOnError)
	output := fs.String("output", "", "write to this path (one input only; default overwrites input)")
	fs.StringVar(output, "o", "", "alias for --output")
	inPlace := fs.Bool("in-place", false, "replace each input file (default)")
	force := fs.Bool("force", false, "overwrite an existing separate output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return processMIDIInputs(fs.Args(), *output, *inPlace, *force, reverseMIDI)
}

type notePair struct {
	onIndex  int
	offIndex int
}

func analyzeNotes(track Track) ([]notePair, map[int]bool, []int, []int) {
	queues := make(map[int][]int)
	heads := make(map[int]int)
	var pairs []notePair
	matched := make(map[int]bool)
	var unmatchedOffs []int
	for i, event := range track.Events {
		key, isOn, isOff, ok := noteEvent(event)
		if !ok {
			continue
		}
		if isOn {
			queues[key] = append(queues[key], i)
		} else if isOff {
			queue := queues[key]
			head := heads[key]
			if head < len(queue) {
				onIndex := queue[head]
				heads[key] = head + 1
				pairs = append(pairs, notePair{onIndex: onIndex, offIndex: i})
				matched[onIndex] = true
				matched[i] = true
			} else {
				unmatchedOffs = append(unmatchedOffs, i)
			}
		}
	}
	var unmatchedOns []int
	for key, queue := range queues {
		for i := heads[key]; i < len(queue); i++ {
			unmatchedOns = append(unmatchedOns, queue[i])
		}
	}
	sort.Ints(unmatchedOns)
	sort.Ints(unmatchedOffs)
	return pairs, matched, unmatchedOns, unmatchedOffs
}

func noteEvent(event Event) (int, bool, bool, bool) {
	if len(event.Data) != 2 {
		return 0, false, false, false
	}
	kind := event.Status & 0xf0
	channel := int(event.Status & 0x0f)
	switch kind {
	case 0x90:
		key := channel*128 + int(event.Data[0])
		if event.Data[1] == 0 {
			return key, false, true, true
		}
		return key, true, false, true
	case 0x80:
		return channel*128 + int(event.Data[0]), false, true, true
	default:
		return 0, false, false, false
	}
}

func reverseMIDI(m *MIDI) error {
	if m.Format == 2 {
		return errors.New("reversing MIDI format 2 is not supported")
	}
	tempoMap, err := buildTempoMap(m)
	if err != nil {
		return err
	}
	var duration uint64
	for _, track := range m.Tracks {
		if track.EndTick > duration {
			duration = track.EndTick
		}
		for _, event := range track.Events {
			if event.Tick > duration {
				duration = event.Tick
			}
		}
	}
	if len(m.Tracks) == 0 {
		return errors.New("MIDI contains no tracks")
	}
	reversedTempo := []Event{{Tick: 0, Status: 0xff, MetaType: 0x51, Data: tempoBytes(tempoAtTick(tempoMap, duration)), Order: -100000}}
	for i := 1; i < len(tempoMap); i++ {
		point := tempoMap[i]
		if point.Tick > duration {
			continue
		}
		reversedTempo = append(reversedTempo, Event{
			Tick:     duration - point.Tick,
			Status:   0xff,
			MetaType: 0x51,
			Data:     tempoBytes(tempoMap[i-1].Tempo),
			Order:    -99999 + i,
		})
	}
	for ti := range m.Tracks {
		track := &m.Tracks[ti]
		pairs, matched, unmatchedOns, unmatchedOffs := analyzeNotes(*track)
		var events []Event
		for _, pair := range pairs {
			on := track.Events[pair.onIndex]
			off := track.Events[pair.offIndex]
			if off.Tick < on.Tick {
				continue
			}
			events = append(events,
				Event{Tick: duration - off.Tick, Status: byte(0x90 | (on.Status & 0x0f)), Data: []byte{on.Data[0], on.Data[1]}, Order: -off.Order},
				Event{Tick: duration - on.Tick, Status: byte(0x80 | (on.Status & 0x0f)), Data: []byte{on.Data[0], off.Data[1]}, Order: -on.Order},
			)
		}
		for _, onIndex := range unmatchedOns {
			on := track.Events[onIndex]
			end := track.EndTick
			if end < on.Tick {
				end = on.Tick
			}
			events = append(events,
				Event{Tick: duration - end, Status: byte(0x90 | (on.Status & 0x0f)), Data: []byte{on.Data[0], on.Data[1]}, Order: -on.Order},
				Event{Tick: duration - on.Tick, Status: byte(0x80 | (on.Status & 0x0f)), Data: []byte{on.Data[0], 0}, Order: -on.Order + 1},
			)
		}
		for _, offIndex := range unmatchedOffs {
			off := track.Events[offIndex]
			copyEvent := cloneEvent(off)
			copyEvent.Tick = duration - off.Tick
			copyEvent.Order = -off.Order
			events = append(events, copyEvent)
		}
		for i, event := range track.Events {
			if matched[i] {
				continue
			}
			if _, isOn, isOff, ok := noteEvent(event); ok && (isOn || isOff) {
				continue
			}
			if event.Status == 0xff && event.MetaType == 0x51 {
				continue
			}
			copyEvent := cloneEvent(event)
			copyEvent.Tick = duration - event.Tick
			copyEvent.Order = -event.Order
			if event.Status == 0xff && event.MetaType == 0x03 {
				copyEvent.Tick = 0
				copyEvent.Order = -100000 + event.Order
			}
			events = append(events, copyEvent)
		}
		if ti == 0 {
			events = append(events, reversedTempo...)
		}
		track.Events = events
		track.EndTick = duration
	}
	return nil
}

func noteOnIndices(track Track) []int {
	var result []int
	for i, event := range track.Events {
		_, isOn, _, ok := noteEvent(event)
		if ok && isOn {
			result = append(result, i)
		}
	}
	return result
}

func cloneEvent(event Event) Event {
	event.Data = append([]byte(nil), event.Data...)
	return event
}

func tempoBytes(tempo uint32) []byte {
	return []byte{byte(tempo >> 16), byte(tempo >> 8), byte(tempo)}
}

func tempoAtTick(points []tempoPoint, tick uint64) uint32 {
	index := sort.Search(len(points), func(i int) bool { return points[i].Tick > tick }) - 1
	if index < 0 {
		return defaultTempo
	}
	return points[index].Tempo
}

func runVolume(args []string) error {
	fs := flag.NewFlagSet("volume", flag.ContinueOnError)
	target := fs.Int("target", 127, "target peak CC7 volume (0-127)")
	output := fs.String("output", "", "write to this path (one input only; default overwrites input)")
	fs.StringVar(output, "o", "", "alias for --output")
	inPlace := fs.Bool("in-place", false, "replace each input file (default)")
	force := fs.Bool("force", false, "overwrite an existing separate output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *target < 0 || *target > 127 {
		return errors.New("--target must be between 0 and 127")
	}
	return processMIDIInputs(fs.Args(), *output, *inPlace, *force, func(m *MIDI) error {
		return normalizeVolume(m, byte(*target))
	})
}

func normalizeVolume(m *MIDI, target byte) error {
	maxValue := byte(0)
	used := make(map[int]bool)
	hasCC7 := make(map[int]bool)
	atZero := make(map[int]bool)
	seenCC7 := make(map[int]bool)
	firstValue := make(map[int]byte)
	firstTick := make(map[int]uint64)
	for ti := range m.Tracks {
		for ei := range m.Tracks[ti].Events {
			event := &m.Tracks[ti].Events[ei]
			if event.Status < 0x80 || event.Status > 0xef {
				continue
			}
			channel := int(event.Status & 0x0f)
			used[channel] = true
			if event.Status&0xf0 == 0xb0 && len(event.Data) == 2 && event.Data[0] == 7 {
				hasCC7[channel] = true
				if event.Data[1] > maxValue {
					maxValue = event.Data[1]
				}
				if !seenCC7[channel] || event.Tick < firstTick[channel] {
					firstValue[channel] = event.Data[1]
					firstTick[channel] = event.Tick
					seenCC7[channel] = true
				}
				if event.Tick == 0 {
					atZero[channel] = true
				}
			}
		}
	}
	if len(m.Tracks) == 0 {
		return errors.New("MIDI contains no tracks")
	}
	if maxValue > 0 {
		scale := float64(target) * 100 / float64(maxValue)
		for ti := range m.Tracks {
			for ei := range m.Tracks[ti].Events {
				event := &m.Tracks[ti].Events[ei]
				if event.Status&0xf0 == 0xb0 && len(event.Data) == 2 && event.Data[0] == 7 {
					event.Data[1] = scaleMIDIValue(event.Data[1], scale, false)
				}
			}
		}
	} else {
		for ti := range m.Tracks {
			for ei := range m.Tracks[ti].Events {
				event := &m.Tracks[ti].Events[ei]
				if event.Status&0xf0 == 0xb0 && len(event.Data) == 2 && event.Data[0] == 7 {
					event.Data[1] = target
				}
			}
		}
	}
	nextOrder := -100
	for channel := 0; channel < 16; channel++ {
		if !used[channel] || atZero[channel] {
			continue
		}
		value := target
		if hasCC7[channel] && maxValue > 0 {
			value = scaleMIDIValue(firstValue[channel], float64(target)*100/float64(maxValue), false)
		}
		m.Tracks[0].Events = append(m.Tracks[0].Events, Event{
			Tick: 0, Status: byte(0xb0 | channel), Data: []byte{7, value}, Order: nextOrder,
		})
		nextOrder++
	}
	return nil
}

func cutMIDI(m *MIDI, startSeconds, endSeconds float64) (*MIDI, error) {
	if m.Format == 2 {
		return nil, errors.New("cutting MIDI format 2 is not supported")
	}
	tempoMap, err := buildTempoMap(m)
	if err != nil {
		return nil, err
	}
	durationUS, err := midiDurationUS(m, tempoMap)
	if err != nil {
		return nil, err
	}
	startUS := uint64(math.Round(startSeconds * 1_000_000))
	endUS := uint64(math.Round(endSeconds * 1_000_000))
	if endUS > durationUS {
		return nil, fmt.Errorf("end time %.3f seconds exceeds MIDI duration %.3f seconds", endSeconds, float64(durationUS)/1_000_000)
	}
	startTick, err := usToTick(startUS, tempoMap, m.Division)
	if err != nil {
		return nil, err
	}
	endTick, err := usToTick(endUS, tempoMap, m.Division)
	if err != nil {
		return nil, err
	}
	if endTick <= startTick {
		return nil, errors.New("selected range is shorter than one MIDI tick")
	}

	out := &MIDI{Format: m.Format, Division: m.Division, Tracks: make([]Track, len(m.Tracks))}
	for ti, track := range m.Tracks {
		pairs, matched, unmatchedOns, unmatchedOffs := analyzeNotes(track)
		noteIndexes := make(map[int]bool, len(matched)+len(unmatchedOffs))
		for index := range matched {
			noteIndexes[index] = true
		}
		for _, index := range unmatchedOffs {
			noteIndexes[index] = true
		}
		for _, index := range unmatchedOns {
			noteIndexes[index] = true
		}
		var events []Event
		state := make(map[string]Event)
		for i, event := range track.Events {
			if event.Tick >= startTick {
				break
			}
			if isChannelStateEvent(event) {
				state[channelStateKey(event)] = event
			}
			if event.Status == 0xff && (event.MetaType == 0x58 || event.MetaType == 0x59) {
				state[fmt.Sprintf("meta-%02x", event.MetaType)] = event
			}
			if i == 0 && event.Status == 0xff && event.MetaType == 0x03 {
				copyEvent := cloneEvent(event)
				copyEvent.Tick = 0
				copyEvent.Order = -200000 + event.Order
				events = append(events, copyEvent)
			}
		}
		stateEvents := make([]Event, 0, len(state))
		for _, event := range state {
			stateEvents = append(stateEvents, event)
		}
		sort.SliceStable(stateEvents, func(i, j int) bool { return stateEvents[i].Order < stateEvents[j].Order })
		for i, event := range stateEvents {
			copyEvent := cloneEvent(event)
			copyEvent.Tick = 0
			copyEvent.Order = -100000 + i
			events = append(events, copyEvent)
		}

		for _, pair := range pairs {
			on := track.Events[pair.onIndex]
			off := track.Events[pair.offIndex]
			if off.Tick <= startTick || on.Tick >= endTick {
				continue
			}
			onTick := on.Tick
			if onTick < startTick {
				onTick = startTick
			}
			offTick := off.Tick
			if offTick > endTick {
				offTick = endTick
			}
			if offTick <= onTick {
				continue
			}
			startEvent := cloneEvent(on)
			startEvent.Tick = onTick - startTick
			if on.Tick < startTick {
				startEvent.Order = -50000 + on.Order
			}
			events = append(events, startEvent)
			endEvent := cloneEvent(off)
			endEvent.Tick = offTick - startTick
			if off.Tick > endTick {
				endEvent.Status = byte(0x80 | (on.Status & 0x0f))
				endEvent.Data = []byte{on.Data[0], 0}
				endEvent.Order = 100000 + off.Order
			}
			events = append(events, endEvent)
		}
		for _, index := range noteOnIndices(track) {
			if matched[index] {
				continue
			}
			on := track.Events[index]
			if on.Tick >= endTick {
				continue
			}
			startAt := on.Tick
			if startAt < startTick {
				startAt = startTick
			}
			startEvent := cloneEvent(on)
			startEvent.Tick = startAt - startTick
			if on.Tick < startTick {
				startEvent.Order = -50000 + on.Order
			}
			events = append(events, startEvent)
			events = append(events, Event{
				Tick: endTick - startTick, Status: byte(0x80 | (on.Status & 0x0f)),
				Data: []byte{on.Data[0], 0}, Order: 100000 + on.Order,
			})
		}
		for _, index := range unmatchedOffs {
			event := track.Events[index]
			if event.Tick >= startTick && event.Tick <= endTick {
				copyEvent := cloneEvent(event)
				copyEvent.Tick = event.Tick - startTick
				events = append(events, copyEvent)
			}
		}
		for i, event := range track.Events {
			if noteIndexes[i] || (event.Status == 0xff && event.MetaType == 0x51) {
				continue
			}
			if event.Tick < startTick || event.Tick > endTick {
				continue
			}
			if event.Status == 0xff && event.MetaType == 0x03 && event.Tick == 0 {
				continue
			}
			copyEvent := cloneEvent(event)
			copyEvent.Tick = event.Tick - startTick
			events = append(events, copyEvent)
		}
		out.Tracks[ti] = Track{Events: events, EndTick: endTick - startTick}
	}

	if len(out.Tracks) == 0 {
		return nil, errors.New("MIDI contains no tracks")
	}
	for i, point := range tempoMap {
		if i == 0 || (point.Tick > startTick && point.Tick <= endTick) {
			tick := uint64(0)
			tempo := point.Tempo
			if i > 0 {
				tick = point.Tick - startTick
			}
			out.Tracks[0].Events = append(out.Tracks[0].Events, Event{
				Tick: tick, Status: 0xff, MetaType: 0x51, Data: tempoBytes(tempo), Order: -300000 + i,
			})
		}
	}
	return out, nil
}

func isChannelStateEvent(event Event) bool {
	if event.Status < 0x80 || event.Status > 0xef {
		return false
	}
	switch event.Status & 0xf0 {
	case 0xa0, 0xb0, 0xc0, 0xd0, 0xe0:
		return len(event.Data) > 0
	default:
		return false
	}
}

func channelStateKey(event Event) string {
	kind := event.Status & 0xf0
	if (kind == 0xb0 || kind == 0xa0) && len(event.Data) > 0 {
		return fmt.Sprintf("%02x-%02x", event.Status, event.Data[0])
	}
	return fmt.Sprintf("%02x", event.Status)
}

func usToTick(us uint64, points []tempoPoint, division uint16) (uint64, error) {
	index := sort.Search(len(points), func(i int) bool { return points[i].US > us }) - 1
	if index < 0 {
		return 0, errors.New("tempo map has no initial point")
	}
	point := points[index]
	hi, lo := bits.Mul64(us-point.US, uint64(division))
	if hi >= uint64(point.Tempo) {
		return 0, errors.New("time-to-tick conversion overflow")
	}
	ticks, remainder := bits.Div64(hi, lo, uint64(point.Tempo))
	if remainder >= (uint64(point.Tempo)+1)/2 {
		ticks++
	}
	if point.Tick > math.MaxUint64-ticks {
		return 0, errors.New("time-to-tick conversion overflow")
	}
	return point.Tick + ticks, nil
}

func checkOutputPath(path string, force bool) error {
	if force {
		return nil
	}
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("output already exists: %s (use --force to overwrite)", path)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("cannot check output %s: %w", path, err)
	}
	return nil
}
