package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestCollectReadableNotesPairsEventsAndSortsByStart(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{64, 90}},
			{Tick: 0, Status: 0x90, Data: []byte{60, 110}},
			{Tick: 120, Status: 0x80, Data: []byte{60, 0}},
			{Tick: 240, Status: 0x80, Data: []byte{64, 0}},
		}, EndTick: 240}},
	}

	notes := collectReadableNotes(m)
	if len(notes) != 2 {
		t.Fatalf("note count = %d, want 2", len(notes))
	}
	if notes[0].pitch != 60 || notes[0].velocity != 110 || notes[0].end != 120 {
		t.Errorf("first note = %+v, want C4 velocity 110 ending at tick 120", notes[0])
	}
	if notes[1].pitch != 64 || notes[1].velocity != 90 || notes[1].end != 240 {
		t.Errorf("second note = %+v, want E4 velocity 90 ending at tick 240", notes[1])
	}
}

func TestWriteNoteSummaryRanksFrequentPitches(t *testing.T) {
	notes := []readableNote{
		{channel: 1, pitch: 60},
		{channel: 1, pitch: 62},
		{channel: 1, pitch: 60},
	}
	var output bytes.Buffer
	if err := writeNoteSummary(&output, notes); err != nil {
		t.Fatal(err)
	}
	got := output.String()
	if !strings.Contains(got, "MIDI note summary: 3 notes\nch 1  C4 (60): 2 notes\n") {
		t.Fatalf("summary missing top pitch count:\n%s", got)
	}
}

func TestFormatNoteTime(t *testing.T) {
	if got := formatNoteTime(65_123_456); got != "01:05.123" {
		t.Fatalf("formatted time = %q, want 01:05.123", got)
	}
}
