package main

import (
	"errors"
	"flag"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

func runSplit(args []string) error {
	fs := flag.NewFlagSet("split", flag.ContinueOnError)
	fromChannelText := fs.String("from-channel", "", "source MIDI channel (1-16)")
	toChannelText := fs.String("to-channel", "", "destination MIDI channel (1-16)")
	voiceLeading := fs.Bool("voice-leading", false, "follow a continuous line by pitch and timing")
	pitchRangeText := fs.String("pitch-range", "", "move notes in an inclusive pitch range, e.g. 49-66")
	excludePitchRangeText := fs.String("exclude-pitch-range", "", "exclude inclusive pitch ranges from selection, e.g. 52-52,56-57")
	timeRangeText := fs.String("time-range", "", "limit selection to note onsets in seconds, e.g. 20.87-65.1")
	merge := fs.Bool("merge", false, "allow moving notes onto an already-used destination channel")
	output := fs.String("output", "", "write to this path (one input only; default overwrites input)")
	fs.StringVar(output, "o", "", "alias for --output")
	inPlace := fs.Bool("in-place", false, "replace each input file (default)")
	force := fs.Bool("force", false, "overwrite an existing separate output")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fromChannel, err := parseChannelNumber(*fromChannelText)
	if err != nil {
		return fmt.Errorf("--from-channel: %w", err)
	}
	toChannel, err := parseChannelNumber(*toChannelText)
	if err != nil {
		return fmt.Errorf("--to-channel: %w", err)
	}
	if fromChannel == toChannel {
		return errors.New("--from-channel and --to-channel must be different")
	}
	hasPitchRange := *pitchRangeText != ""
	hasExcludedRange := *excludePitchRangeText != ""
	if *voiceLeading && (hasPitchRange || hasExcludedRange) {
		return errors.New("--voice-leading cannot be combined with pitch ranges")
	}
	if !*voiceLeading && !hasPitchRange && !hasExcludedRange {
		return errors.New("specify --voice-leading or at least one pitch range")
	}

	var selectedRange *pitchRange
	var excludedRanges []pitchRange
	if hasPitchRange {
		low, high, parseErr := parsePitchRange(*pitchRangeText)
		if parseErr != nil {
			return fmt.Errorf("--pitch-range: %w", parseErr)
		}
		selectedRange = &pitchRange{low: low, high: high}
	}
	if hasExcludedRange {
		excludedRanges, err = parsePitchRangeList(*excludePitchRangeText)
		if err != nil {
			return fmt.Errorf("--exclude-pitch-range: %w", err)
		}
	}
	var selectedTimeRange *noteTimeRange
	if *timeRangeText != "" {
		start, end, parseErr := parseNoteTimeRange(*timeRangeText)
		if parseErr != nil {
			return fmt.Errorf("--time-range: %w", parseErr)
		}
		selectedTimeRange = &noteTimeRange{startSeconds: start, endSeconds: end}
	}

	var movedNotes int
	err = processMIDIInputs(fs.Args(), *output, *inPlace, *force, func(m *MIDI) error {
		moved, err := splitMIDI(m, fromChannel-1, toChannel-1, *voiceLeading, selectedRange, excludedRanges, selectedTimeRange, *merge)
		if err != nil {
			return err
		}
		if moved == 0 {
			return errors.New("note selection matched no notes")
		}
		movedNotes += moved
		return nil
	})
	if err != nil {
		return err
	}
	fmt.Printf("Moved %d notes from MIDI channel %d to %d\n", movedNotes, fromChannel, toChannel)
	return nil
}

func parsePitchRange(value string) (int, int, error) {
	parts := strings.Split(value, "-")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid range %q (use e.g. 60-84)", value)
	}
	low, err := strconv.Atoi(strings.TrimSpace(parts[0]))
	if err != nil || low < 0 || low > 127 {
		return 0, 0, fmt.Errorf("invalid lower pitch in %q (use 0-127)", value)
	}
	high, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || high < 0 || high > 127 {
		return 0, 0, fmt.Errorf("invalid upper pitch in %q (use 0-127)", value)
	}
	if low > high {
		return 0, 0, errors.New("range start must not exceed range end")
	}
	return low, high, nil
}

func parsePitchRangeList(value string) ([]pitchRange, error) {
	parts := strings.Split(value, ",")
	ranges := make([]pitchRange, 0, len(parts))
	for _, part := range parts {
		low, high, err := parsePitchRange(strings.TrimSpace(part))
		if err != nil {
			return nil, err
		}
		ranges = append(ranges, pitchRange{low: low, high: high})
	}
	return ranges, nil
}

type noteTimeRange struct {
	startSeconds float64
	endSeconds   float64
}

func parseNoteTimeRange(value string) (float64, float64, error) {
	parts := strings.Split(value, "-")
	if len(parts) != 2 {
		return 0, 0, fmt.Errorf("invalid range %q (use start-end seconds)", value)
	}
	start, err := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
	if err != nil || math.IsNaN(start) || math.IsInf(start, 0) || start < 0 {
		return 0, 0, fmt.Errorf("invalid start time in %q", value)
	}
	end, err := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
	if err != nil || math.IsNaN(end) || math.IsInf(end, 0) || end < 0 {
		return 0, 0, fmt.Errorf("invalid end time in %q", value)
	}
	if start > end {
		return 0, 0, errors.New("range start must not exceed range end")
	}
	return start, end, nil
}

type splitNoteKey struct {
	channel int
	pitch   int
}

type pitchRange struct {
	low  int
	high int
}

type splitNote struct {
	channel  int
	pitch    int
	velocity byte
	start    uint64
	end      uint64
	onIndex  int
	offIndex int
	voice    bool
}

func splitMIDI(m *MIDI, fromChannel, toChannel int, voiceLeading bool, selectedRange *pitchRange, excludedRanges []pitchRange, selectedTimeRange *noteTimeRange, merge bool) (int, error) {
	targetInUse := false
	sourceHasNotes := false
	for _, track := range m.Tracks {
		for _, event := range track.Events {
			if event.Status < 0x80 || event.Status > 0xef {
				continue
			}
			channel := int(event.Status & 0x0f)
			if channel == toChannel {
				targetInUse = true
			}
			if channel == fromChannel && (event.Status&0xf0 == 0x80 || event.Status&0xf0 == 0x90) && len(event.Data) == 2 && (event.Status&0xf0 == 0x80 || event.Data[1] > 0) {
				sourceHasNotes = true
			}
		}
	}
	if targetInUse && !merge {
		return 0, fmt.Errorf("destination MIDI channel %d is already used", toChannel+1)
	}
	if !sourceHasNotes {
		return 0, fmt.Errorf("source MIDI channel %d has no notes", fromChannel+1)
	}

	var tempoMap []tempoPoint
	if selectedTimeRange != nil {
		var err error
		tempoMap, err = buildTempoMap(m)
		if err != nil {
			return 0, err
		}
	}

	moved := 0
	for ti := range m.Tracks {
		track := &m.Tracks[ti]
		trackEnd := track.EndTick
		for _, event := range track.Events {
			if event.Tick > trackEnd {
				trackEnd = event.Tick
			}
		}
		notes := collectSplitNotes(track, fromChannel, trackEnd)
		if voiceLeading {
			markVoiceLeading(notes, m.Division)
		}
		for ni := range notes {
			note := &notes[ni]
			inRange := selectedRange == nil || (note.pitch >= selectedRange.low && note.pitch <= selectedRange.high)
			excluded := pitchInRanges(note.pitch, excludedRanges)
			inTimeRange := true
			if selectedTimeRange != nil {
				startUS, err := tickToUS(note.start, tempoMap, m.Division)
				if err != nil {
					return moved, err
				}
				startSeconds := float64(startUS) / 1_000_000
				inTimeRange = startSeconds >= selectedTimeRange.startSeconds && startSeconds <= selectedTimeRange.endSeconds
			}
			selected := inTimeRange && (note.voice || (!voiceLeading && inRange && !excluded))
			if !selected {
				continue
			}
			on := &track.Events[note.onIndex]
			on.Status = on.Status&0xf0 | byte(toChannel)
			if note.offIndex >= 0 {
				off := &track.Events[note.offIndex]
				off.Status = off.Status&0xf0 | byte(toChannel)
			}
			moved++
		}
	}
	return moved, nil
}

func pitchInRanges(pitch int, ranges []pitchRange) bool {
	for _, pitchRange := range ranges {
		if pitch >= pitchRange.low && pitch <= pitchRange.high {
			return true
		}
	}
	return false
}

func markVoiceLeading(notes []splitNote, division uint16) {
	if len(notes) == 0 {
		return
	}
	quarter := uint64(division)
	if quarter == 0 {
		quarter = 480
	}
	maxGap := 2 * quarter
	overlapWindow := quarter / 2
	order := make([]int, len(notes))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		left, right := notes[order[i]], notes[order[j]]
		if left.start != right.start {
			return left.start < right.start
		}
		return left.pitch > right.pitch
	})

	firstStart := notes[order[0]].start
	seedWindow := firstStart + 8*quarter
	seed := order[0]
	seedPitch := -1
	for _, noteIndex := range order {
		note := notes[noteIndex]
		if note.start > seedWindow {
			break
		}
		if note.pitch > seedPitch {
			seed = noteIndex
			seedPitch = note.pitch
		}
	}
	notes[seed].voice = true
	current := seed
	for {
		currentNote := notes[current]
		earliestStart := uint64(0)
		if currentNote.end > overlapWindow {
			earliestStart = currentNote.end - overlapWindow
		}
		latestStart := currentNote.end + maxGap
		best := -1
		bestScore := math.Inf(1)
		for candidateIndex, candidate := range notes {
			if candidate.voice || candidateIndex == current || candidate.start < earliestStart ||
				candidate.start > latestStart || candidate.end <= currentNote.end ||
				candidate.start <= currentNote.start {
				continue
			}
			pitchDistance := math.Abs(float64(candidate.pitch - currentNote.pitch))
			timeDistance := float64(absUint64Difference(candidate.start, currentNote.end)) / float64(quarter)
			duration := candidate.end - candidate.start
			shortNotePenalty := math.Max(0, 0.5-float64(duration)/float64(quarter)) * 1.5
			score := pitchDistance + timeDistance*1.5 + shortNotePenalty
			if score < bestScore || (score == bestScore && (best < 0 || candidate.pitch > notes[best].pitch)) {
				best = candidateIndex
				bestScore = score
			}
		}
		if best < 0 {
			nextStart := uint64(math.MaxUint64)
			for _, candidateIndex := range order {
				candidate := notes[candidateIndex]
				if candidate.voice || candidate.start <= currentNote.end || candidate.start >= nextStart {
					continue
				}
				nextStart = candidate.start
			}
			if nextStart == math.MaxUint64 {
				return
			}
			for _, candidateIndex := range order {
				candidate := notes[candidateIndex]
				if candidate.voice || candidate.start != nextStart {
					continue
				}
				pitchDistance := math.Abs(float64(candidate.pitch - currentNote.pitch))
				duration := candidate.end - candidate.start
				shortNotePenalty := math.Max(0, 0.5-float64(duration)/float64(quarter)) * 1.5
				score := pitchDistance + shortNotePenalty
				if score < bestScore || (score == bestScore && (best < 0 || candidate.pitch > notes[best].pitch)) {
					best = candidateIndex
					bestScore = score
				}
			}
		}
		if best < 0 {
			return
		}
		notes[best].voice = true
		current = best
	}
}

func absUint64Difference(left, right uint64) uint64 {
	if left >= right {
		return left - right
	}
	return right - left
}

func collectSplitNotes(track *Track, channel int, trackEnd uint64) []splitNote {
	notes := make([]splitNote, 0)
	open := make(map[splitNoteKey][]int)
	openAt := make(map[splitNoteKey]int)
	for ei, event := range track.Events {
		if event.Status < 0x80 || event.Status > 0xef || int(event.Status&0x0f) != channel || len(event.Data) != 2 {
			continue
		}
		kind := event.Status & 0xf0
		if kind != 0x80 && kind != 0x90 {
			continue
		}
		key := splitNoteKey{channel: channel, pitch: int(event.Data[0])}
		if kind == 0x90 && event.Data[1] > 0 {
			end := trackEnd
			if end < event.Tick {
				end = event.Tick
			}
			noteIndex := len(notes)
			notes = append(notes, splitNote{
				channel:  channel,
				pitch:    key.pitch,
				velocity: event.Data[1],
				start:    event.Tick,
				end:      end,
				onIndex:  ei,
				offIndex: -1,
			})
			open[key] = append(open[key], noteIndex)
			continue
		}
		queue := open[key]
		next := openAt[key]
		if next >= len(queue) {
			continue
		}
		noteIndex := queue[next]
		openAt[key] = next + 1
		notes[noteIndex].end = event.Tick
		notes[noteIndex].offIndex = ei
	}
	return notes
}
