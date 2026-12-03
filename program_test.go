package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProgramHelpListsGeneralMIDIInstruments(t *testing.T) {
	if len(generalMIDIPrograms) != 128 {
		t.Fatalf("General MIDI instrument count = %d, want 128", len(generalMIDIPrograms))
	}

	var output bytes.Buffer
	writeGeneralMIDIProgramList(&output)
	for _, expected := range []string{
		"0  Acoustic Grand Piano",
		"25  Acoustic Guitar (steel)",
		"127  Gunshot",
	} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("instrument list does not contain %q", expected)
		}
	}

	if err := runProgram([]string{"--help"}); err != nil {
		t.Fatalf("program --help returned an error: %v", err)
	}
}

func TestSetMIDIProgramsUpdatesAndAddsChannelPrograms(t *testing.T) {
	m := &MIDI{
		Format:   1,
		Division: 480,
		Tracks: []Track{
			{Events: []Event{
				{Tick: 0, Status: 0xc0, Data: []byte{5}, Order: 0},
				{Tick: 0, Status: 0x90, Data: []byte{60, 90}, Order: 1},
				{Tick: 100, Status: 0x80, Data: []byte{60, 0}, Order: 2},
			}, EndTick: 100},
			{Events: []Event{
				{Tick: 0, Status: 0x91, Data: []byte{64, 90}, Order: 0},
				{Tick: 50, Status: 0xc1, Data: []byte{7}, Order: 1},
				{Tick: 100, Status: 0x81, Data: []byte{64, 0}, Order: 2},
			}, EndTick: 100},
		},
	}

	count, err := setMIDIPrograms(m, map[int]byte{0: 0, 1: 25})
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("updated channel count = %d, want 2", count)
	}

	programs := make(map[int]byte)
	initialChannelTwoProgram := false
	channelTwoProgramChanges := 0
	for _, track := range m.Tracks {
		for _, event := range track.Events {
			if event.Status&0xf0 == 0xc0 && len(event.Data) == 1 {
				programs[int(event.Status&0x0f)] = event.Data[0]
				if event.Status == 0xc1 {
					channelTwoProgramChanges++
					if event.Tick == 0 {
						initialChannelTwoProgram = event.Data[0] == 25
					}
				}
			}
		}
	}
	if programs[0] != 0 || programs[1] != 25 {
		t.Fatalf("channel programs = %v, want channel 1=0 and channel 2=25", programs)
	}
	if !initialChannelTwoProgram || channelTwoProgramChanges != 2 {
		t.Fatalf("channel 2 program changes = %d, initial set = %v; want updated later change and initial program 25", channelTwoProgramChanges, initialChannelTwoProgram)
	}
	if len(m.Tracks[0].Events) != 4 {
		t.Fatalf("first track event count = %d, want inserted channel 2 program change", len(m.Tracks[0].Events))
	}
}

func TestSetMIDIProgramsRejectsMissingChannelWithoutMutation(t *testing.T) {
	m := &MIDI{Format: 0, Division: 480, Tracks: []Track{{Events: []Event{
		{Tick: 0, Status: 0x90, Data: []byte{60, 90}, Order: 0},
	}}}}
	before := m.Tracks[0].Events[0].Status

	if _, err := setMIDIPrograms(m, map[int]byte{0: 25, 1: 25}); err == nil {
		t.Fatal("expected an error for an absent channel")
	}
	if got := m.Tracks[0].Events[0].Status; got != before {
		t.Fatalf("MIDI changed after validation failed: status 0x%02x", got)
	}
	if len(m.Tracks[0].Events) != 1 {
		t.Fatalf("event count = %d after validation failed, want 1", len(m.Tracks[0].Events))
	}
}

func TestRunProgramUpdatesInputInPlace(t *testing.T) {
	input := filepath.Join(t.TempDir(), "song.mid")
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x91, Data: []byte{60, 90}, Order: 0},
			{Tick: 100, Status: 0x81, Data: []byte{60, 0}, Order: 1},
		}, EndTick: 100}},
	}
	data, err := writeMIDI(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}

	if err := run([]string{"program", "--map", "2=25", input}); err != nil {
		t.Fatal(err)
	}
	updated, err := readMIDIFile(input)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range updated.Tracks[0].Events {
		if event.Status == 0xc1 && len(event.Data) == 1 && event.Data[0] == 25 {
			found = true
		}
	}
	if !found {
		t.Fatal("program change for MIDI channel 2 was not written")
	}
}
