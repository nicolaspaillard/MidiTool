package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSplitPitchRangeMovesOnlyMatchingNotes(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 100}},
			{Tick: 0, Status: 0x90, Data: []byte{72, 100}},
			{Tick: 10, Status: 0x80, Data: []byte{60, 0}},
			{Tick: 10, Status: 0x80, Data: []byte{72, 0}},
		}, EndTick: 10}},
	}

	moved, err := splitMIDI(m, 0, 1, false, &pitchRange{low: 60, high: 60}, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if moved != 1 {
		t.Fatalf("moved note count = %d, want 1", moved)
	}
	if got := m.Tracks[0].Events[0].Status & 0x0f; got != 1 {
		t.Fatalf("selected note channel = %d, want 1", got)
	}
	if got := m.Tracks[0].Events[2].Status & 0x0f; got != 1 {
		t.Fatalf("selected note-off channel = %d, want 1", got)
	}
	if got := m.Tracks[0].Events[1].Status & 0x0f; got != 0 {
		t.Fatalf("unselected note channel = %d, want 0", got)
	}
}

func TestSplitExcludePitchRangeMovesOnlyNotesOutsideRange(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{45, 100}},
			{Tick: 0, Status: 0x90, Data: []byte{60, 100}},
			{Tick: 10, Status: 0x80, Data: []byte{45, 0}},
			{Tick: 10, Status: 0x80, Data: []byte{60, 0}},
		}, EndTick: 10}},
	}

	moved, err := splitMIDI(m, 0, 1, false, nil, []pitchRange{{low: 45, high: 45}}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if moved != 1 {
		t.Fatalf("moved note count = %d, want 1", moved)
	}
	for i, want := range []byte{0, 1, 0, 1} {
		if got := m.Tracks[0].Events[i].Status & 0x0f; got != want {
			t.Errorf("event %d channel = %d, want %d", i, got, want)
		}
	}
}

func TestSplitRefusesUsedDestinationWithoutChangingMIDI(t *testing.T) {
	m := &MIDI{
		Format: 0,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 100}},
			{Tick: 10, Status: 0x80, Data: []byte{60, 0}},
			{Tick: 0, Status: 0xb1, Data: []byte{7, 100}},
		}}},
	}
	before := m.Tracks[0].Events[0].Status
	if _, err := splitMIDI(m, 0, 1, false, &pitchRange{low: 0, high: 127}, nil, nil, false); err == nil {
		t.Fatal("expected used destination channel to be rejected")
	}
	if got := m.Tracks[0].Events[0].Status; got != before {
		t.Fatalf("source note channel changed to %d after error", got&0x0f)
	}
}

func TestSplitVoiceLeadingContinuesPastHigherHarmony(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 10,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 100}},
			{Tick: 0, Status: 0x90, Data: []byte{72, 100}},
			{Tick: 100, Status: 0x80, Data: []byte{72, 0}},
			{Tick: 100, Status: 0x90, Data: []byte{84, 100}},
			{Tick: 100, Status: 0x90, Data: []byte{65, 100}},
			{Tick: 120, Status: 0x80, Data: []byte{84, 0}},
			{Tick: 120, Status: 0x80, Data: []byte{65, 0}},
			{Tick: 140, Status: 0x80, Data: []byte{60, 0}},
		}, EndTick: 140}},
	}

	moved, err := splitMIDI(m, 0, 1, true, nil, nil, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if moved != 2 {
		t.Fatalf("moved note count = %d, want 2", moved)
	}
	wantChannels := []byte{0, 1, 1, 0, 1, 0, 1, 0}
	for i, event := range m.Tracks[0].Events {
		if got := event.Status & 0x0f; got != wantChannels[i] {
			t.Errorf("event %d channel = %d, want %d", i, got, wantChannels[i])
		}
	}
}

func TestSplitCanMergeIntoUsedChannelWhenExplicit(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x91, Data: []byte{60, 100}},
			{Tick: 0, Status: 0x90, Data: []byte{72, 100}},
			{Tick: 10, Status: 0x81, Data: []byte{60, 0}},
		}, EndTick: 10}},
	}
	moved, err := splitMIDI(m, 1, 0, false, &pitchRange{low: 60, high: 60}, nil, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if moved != 1 {
		t.Fatalf("moved note count = %d, want 1", moved)
	}
	if got := m.Tracks[0].Events[0].Status & 0x0f; got != 0 {
		t.Fatalf("merged note channel = %d, want 0", got)
	}
}

func TestSplitCanExcludeMultiplePitchRangesFromSelectedRange(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{45, 100}},
			{Tick: 0, Status: 0x90, Data: []byte{50, 100}},
			{Tick: 0, Status: 0x90, Data: []byte{52, 100}},
			{Tick: 0, Status: 0x90, Data: []byte{56, 100}},
			{Tick: 0, Status: 0x90, Data: []byte{57, 100}},
			{Tick: 0, Status: 0x90, Data: []byte{60, 100}},
			{Tick: 10, Status: 0x80, Data: []byte{45, 0}},
			{Tick: 10, Status: 0x80, Data: []byte{50, 0}},
			{Tick: 10, Status: 0x80, Data: []byte{52, 0}},
			{Tick: 10, Status: 0x80, Data: []byte{56, 0}},
			{Tick: 10, Status: 0x80, Data: []byte{57, 0}},
			{Tick: 10, Status: 0x80, Data: []byte{60, 0}},
		}, EndTick: 10}},
	}

	excluded := []pitchRange{{low: 52, high: 52}, {low: 56, high: 57}}
	moved, err := splitMIDI(m, 0, 1, false, &pitchRange{low: 49, high: 66}, excluded, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	if moved != 2 {
		t.Fatalf("moved note count = %d, want 2", moved)
	}
	wantChannels := []byte{0, 1, 0, 0, 0, 1, 0, 1, 0, 0, 0, 1}
	for i, want := range wantChannels {
		if got := m.Tracks[0].Events[i].Status & 0x0f; got != want {
			t.Errorf("event %d channel = %d, want %d", i, got, want)
		}
	}
}

func TestSplitCLIRequiresOneSelectionMethod(t *testing.T) {
	input := writeTestMIDI(t, filepath.Join(t.TempDir(), "song.mid"))
	for _, selection := range [][]string{{}, {"--voice-leading", "--pitch-range", "60-72"}, {"--voice-leading", "--exclude-pitch-range", "60-60"}, {"--top-line"}} {
		args := []string{"split", "--from-channel", "1", "--to-channel", "2"}
		args = append(args, selection...)
		args = append(args, input)
		if err := run(args); err == nil {
			t.Errorf("run(%v) succeeded, want selection error", args)
		}
	}
}

func TestSplitCLIAllowsExcludingRangeFromSelectedRange(t *testing.T) {
	input := writeTestMIDIWithNotes(t, filepath.Join(t.TempDir(), "song.mid"))
	err := run([]string{
		"split",
		"--from-channel", "1",
		"--to-channel", "2",
		"--pitch-range", "60-72",
		"--exclude-pitch-range", "52-52,56-57",
		input,
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestParsePitchRangeList(t *testing.T) {
	got, err := parsePitchRangeList("52-52, 56-57")
	if err != nil {
		t.Fatal(err)
	}
	want := []pitchRange{{low: 52, high: 52}, {low: 56, high: 57}}
	if len(got) != len(want) {
		t.Fatalf("parsed %d ranges, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("range %d = %+v, want %+v", i, got[i], want[i])
		}
	}
	if _, err := parsePitchRangeList("52-52,,56-57"); err == nil {
		t.Fatal("expected an empty exclusion range to be rejected")
	}
}

func TestSplitTimeRangeSelectsNotesByOnset(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 100}},
			{Tick: 100, Status: 0x80, Data: []byte{60, 0}},
			{Tick: 480, Status: 0x90, Data: []byte{62, 100}},
			{Tick: 580, Status: 0x80, Data: []byte{62, 0}},
			{Tick: 960, Status: 0x90, Data: []byte{64, 100}},
			{Tick: 1060, Status: 0x80, Data: []byte{64, 0}},
		}, EndTick: 1060}},
	}

	moved, err := splitMIDI(m, 0, 1, false, &pitchRange{low: 60, high: 70}, nil, &noteTimeRange{startSeconds: 0.5, endSeconds: 0.5}, false)
	if err != nil {
		t.Fatal(err)
	}
	if moved != 1 {
		t.Fatalf("moved note count = %d, want 1", moved)
	}
	wantChannels := []byte{0, 0, 1, 1, 0, 0}
	for i, want := range wantChannels {
		if got := m.Tracks[0].Events[i].Status & 0x0f; got != want {
			t.Errorf("event %d channel = %d, want %d", i, got, want)
		}
	}
}

func TestParseNoteTimeRange(t *testing.T) {
	start, end, err := parseNoteTimeRange("20.87-65.1")
	if err != nil {
		t.Fatal(err)
	}
	if start != 20.87 || end != 65.1 {
		t.Fatalf("parsed range = %.2f-%.2f, want 20.87-65.1", start, end)
	}
	if _, _, err := parseNoteTimeRange("65-20"); err == nil {
		t.Fatal("expected descending time range to be rejected")
	}
}

func TestSplitOutputOptionPreservesInput(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "song.mid")
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 100}},
			{Tick: 0, Status: 0x90, Data: []byte{72, 100}},
			{Tick: 10, Status: 0x80, Data: []byte{60, 0}},
			{Tick: 10, Status: 0x80, Data: []byte{72, 0}},
		}, EndTick: 10}},
	}
	data, err := writeMIDI(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(dir, "split.mid")
	if err := run([]string{"split", "--from-channel", "1", "--to-channel", "2", "--voice-leading", "-o", output, input}); err != nil {
		t.Fatal(err)
	}
	original, err := readMIDIFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := original.Tracks[0].Events[1].Status & 0x0f; got != 0 {
		t.Fatalf("source note channel = %d, want unchanged 0", got)
	}
	result, err := readMIDIFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Tracks[0].Events[1].Status & 0x0f; got != 1 {
		t.Fatalf("split note channel = %d, want 1", got)
	}
}
