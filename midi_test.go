package main

import (
	"testing"
)

func TestEditMIDIUpdatesVelocityAndAddsChannelVolume(t *testing.T) {
	m := &MIDI{
		Format:   1,
		Division: 480,
		Tracks: []Track{
			{Events: []Event{
				{Tick: 0, Status: 0x90, Data: []byte{60, 42}, Order: 0},
				{Tick: 10, Status: 0x90, Data: []byte{60, 0}, Order: 1},
				{Tick: 20, Status: 0xb0, Data: []byte{7, 80}, Order: 2},
			}, EndTick: 30},
			{Events: []Event{
				{Tick: 0, Status: 0x91, Data: []byte{64, 55}, Order: 0},
			}, EndTick: 30},
		},
	}

	if err := editMIDI(m, MIDIEditOptions{Velocity: 127, Volume: 127}); err != nil {
		t.Fatal(err)
	}
	if got := m.Tracks[0].Events[0].Data[1]; got != 127 {
		t.Fatalf("note-on velocity = %d, want 127", got)
	}
	if got := m.Tracks[0].Events[1].Data[1]; got != 0 {
		t.Fatalf("velocity-zero note-on changed to %d", got)
	}
	if got := m.Tracks[0].Events[2].Data[1]; got != 127 {
		t.Fatalf("existing CC7 = %d, want 127", got)
	}
	for channel := 0; channel < 2; channel++ {
		if !hasCC7AtZero(m.Tracks[0], channel, 127) {
			t.Errorf("expected a time-zero CC7=127 for used MIDI channel %d", channel+1)
		}
	}
	for channel := 2; channel < 16; channel++ {
		if hasCC7AtZero(m.Tracks[0], channel, 127) {
			t.Errorf("unexpected volume event on unused MIDI channel %d", channel+1)
		}
	}
}

func TestEditMIDIRestrictsVelocityChannelsButNotVolume(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 40}, Order: 0},
			{Tick: 0, Status: 0x91, Data: []byte{64, 50}, Order: 1},
		}}},
	}
	if err := editMIDI(m, MIDIEditOptions{
		Velocity: 100, Volume: 127, VelocityChannels: map[int]bool{1: true},
	}); err != nil {
		t.Fatal(err)
	}
	if got := m.Tracks[0].Events[0].Data[1]; got != 40 {
		t.Fatalf("channel 1 velocity = %d, want 40", got)
	}
	if got := m.Tracks[0].Events[1].Data[1]; got != 100 {
		t.Fatalf("channel 2 velocity = %d, want 100", got)
	}
	if !hasCC7AtZero(m.Tracks[0], 0, 127) || !hasCC7AtZero(m.Tracks[0], 1, 127) {
		t.Fatal("volume should still be set on every existing channel")
	}
	if hasCC7AtZero(m.Tracks[0], 2, 127) {
		t.Fatal("volume should not be added to an unused channel")
	}
}

func TestEditMIDISelectsVelocityAndVolumeChannelsIndependently(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 40}, Order: 0},
			{Tick: 0, Status: 0x91, Data: []byte{64, 50}, Order: 1},
			{Tick: 0, Status: 0x92, Data: []byte{67, 60}, Order: 2},
			{Tick: 5, Status: 0xb0, Data: []byte{7, 40}, Order: 3},
		}}},
	}
	if err := editMIDI(m, MIDIEditOptions{
		Velocity:         127,
		Volume:           80,
		VelocityChannels: map[int]bool{0: true, 2: true},
		VolumeChannels:   map[int]bool{1: true},
		VolumeByChannel:  map[int]byte{1: 100},
	}); err != nil {
		t.Fatal(err)
	}
	if got := m.Tracks[0].Events[0].Data[1]; got != 127 {
		t.Errorf("channel 1 velocity = %d, want 127", got)
	}
	if got := m.Tracks[0].Events[1].Data[1]; got != 50 {
		t.Errorf("channel 2 velocity = %d, want unchanged 50", got)
	}
	if got := m.Tracks[0].Events[2].Data[1]; got != 127 {
		t.Errorf("channel 3 velocity = %d, want 127", got)
	}
	if got := m.Tracks[0].Events[3].Data[1]; got != 40 {
		t.Errorf("unselected channel 1 CC7 = %d, want unchanged 40", got)
	}
	if !hasCC7AtZero(m.Tracks[0], 1, 100) {
		t.Fatal("expected per-channel volume map to set channel 2 to 100 at tick zero")
	}
	if hasCC7AtZero(m.Tracks[0], 0, 80) || hasCC7AtZero(m.Tracks[0], 2, 80) {
		t.Fatal("volume should not be added to unselected channels")
	}
}

func TestParseMIDIEditOptionsChannelRangesAndMaps(t *testing.T) {
	options, err := parseMIDIEditOptions(-1, -1, "1-3", "2,4", "", "1=127,3=90", "2=100,4=80")
	if err != nil {
		t.Fatal(err)
	}
	if !options.VelocityChannels[0] || !options.VelocityChannels[1] || !options.VelocityChannels[2] {
		t.Fatal("velocity range did not select channels 1 through 3")
	}
	if len(options.VelocityChannels) != 3 {
		t.Fatalf("velocity range selected %d channels, want 3", len(options.VelocityChannels))
	}
	if options.VelocityByChannel[0] != 127 || options.VelocityByChannel[2] != 90 {
		t.Fatalf("unexpected per-channel velocity map: %v", options.VelocityByChannel)
	}
	if options.VolumeByChannel[1] != 100 || options.VolumeByChannel[3] != 80 {
		t.Fatalf("unexpected per-channel volume map: %v", options.VolumeByChannel)
	}
}

func TestRenameMIDITracksReplacesOrAddsTrackNames(t *testing.T) {
	m := &MIDI{
		Format:   1,
		Division: 480,
		Tracks: []Track{
			{Events: []Event{
				{Tick: 0, Status: 0xff, MetaType: 0x03, Data: []byte("Old name"), Order: 0},
				{Tick: 120, Status: 0xff, MetaType: 0x03, Data: []byte("Later name"), Order: 1},
				{Tick: 0, Status: 0xff, MetaType: 0x51, Data: []byte{7, 0xa1, 0x20}, Order: 2},
			}},
			{Events: []Event{{Tick: 0, Status: 0x90, Data: []byte{60, 90}, Order: 0}}},
		},
	}
	if err := renameMIDITracks(m, []trackNameAssignment{
		{Track: 1, Name: "Lead"},
		{Track: 2, Name: "Counter melody"},
	}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"Lead", "Counter melody"} {
		var names []Event
		for _, event := range m.Tracks[i].Events {
			if event.Status == 0xff && event.MetaType == 0x03 {
				names = append(names, event)
			}
		}
		if len(names) != 1 || names[0].Tick != 0 || string(names[0].Data) != want {
			t.Errorf("track %d name events = %#v, want one tick-zero name %q", i+1, names, want)
		}
	}
	preservedTempo := false
	for _, event := range m.Tracks[0].Events {
		if event.Status == 0xff && event.MetaType == 0x51 {
			preservedTempo = true
		}
	}
	if len(m.Tracks[0].Events) != 2 || !preservedTempo {
		t.Fatal("renaming should preserve unrelated track events")
	}
}

func TestRenameMIDITracksRejectsOutOfRangeTrack(t *testing.T) {
	m := &MIDI{Tracks: []Track{{}}}
	if err := renameMIDITracks(m, []trackNameAssignment{{Track: 2, Name: "Invalid"}}); err == nil {
		t.Fatal("expected an out-of-range track error")
	}
}

func TestParseAndWriteMIDI(t *testing.T) {
	want := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0xff, MetaType: 0x51, Data: []byte{7, 0xa1, 0x20}, Order: 0},
			{Tick: 0, Status: 0xc0, Data: []byte{80}, Order: 1},
			{Tick: 120, Status: 0x90, Data: []byte{60, 90}, Order: 2},
			{Tick: 240, Status: 0x80, Data: []byte{60, 0}, Order: 3},
		}, EndTick: 240}},
	}
	data, err := writeMIDI(want)
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseMIDI(data)
	if err != nil {
		t.Fatal(err)
	}
	if got.Format != want.Format || got.Division != want.Division || len(got.Tracks) != 1 {
		t.Fatalf("unexpected MIDI header: %#v", got)
	}
	if len(got.Tracks[0].Events) != len(want.Tracks[0].Events) {
		t.Fatalf("parsed %d events, want %d", len(got.Tracks[0].Events), len(want.Tracks[0].Events))
	}
	for i, event := range got.Tracks[0].Events {
		expected := want.Tracks[0].Events[i]
		if event.Tick != expected.Tick || event.Status != expected.Status || event.MetaType != expected.MetaType {
			t.Errorf("event %d differs: got %#v, want %#v", i, event, expected)
		}
		if string(event.Data) != string(expected.Data) {
			t.Errorf("event %d data = %v, want %v", i, event.Data, expected.Data)
		}
	}
}

func TestJoinMedleyRespectsTempoAndGap(t *testing.T) {
	first := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0xff, MetaType: 0x51, Data: []byte{0x0f, 0x42, 0x40}, Order: 0},
			{Tick: 480, Status: 0x90, Data: []byte{60, 90}, Order: 1},
		}, EndTick: 480}},
	}
	second := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 480, Status: 0x90, Data: []byte{62, 80}, Order: 0},
		}, EndTick: 480}},
	}

	joined, err := joinMedley([]*MIDI{first, second}, 0.25)
	if err != nil {
		t.Fatal(err)
	}
	if joined.Format != 1 || joined.Division != medleyPPQN || len(joined.Tracks) != 3 {
		t.Fatalf("unexpected medley structure: format %d, division %d, tracks %d", joined.Format, joined.Division, len(joined.Tracks))
	}
	if got := firstNoteTick(joined.Tracks[1]); got != 1920 {
		t.Fatalf("first song note tick = %d, want 1920", got)
	}
	if got := firstNoteTick(joined.Tracks[2]); got != 3360 {
		t.Fatalf("second song note tick = %d, want 3360", got)
	}
	if _, err := parseMIDI(mustWriteMIDI(t, joined)); err != nil {
		t.Fatalf("written medley could not be parsed: %v", err)
	}
}

func hasCC7AtZero(track Track, channel int, value byte) bool {
	for _, event := range track.Events {
		if event.Tick == 0 && event.Status == byte(0xb0|channel) && len(event.Data) == 2 && event.Data[0] == 7 && event.Data[1] == value {
			return true
		}
	}
	return false
}

func firstNoteTick(track Track) uint64 {
	for _, event := range track.Events {
		if event.Status&0xf0 == 0x90 && len(event.Data) == 2 && event.Data[1] > 0 {
			return event.Tick
		}
	}
	return 0
}

func mustWriteMIDI(t *testing.T, m *MIDI) []byte {
	t.Helper()
	data, err := writeMIDI(m)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
