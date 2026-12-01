package main

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestTransformMIDITransposeAndScale(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 80}, Order: 0},
			{Tick: 20, Status: 0x80, Data: []byte{60, 0}, Order: 1},
			{Tick: 0, Status: 0xb0, Data: []byte{7, 100}, Order: 2},
			{Tick: 0, Status: 0xb1, Data: []byte{7, 90}, Order: 3},
			{Tick: 0, Status: 0x91, Data: []byte{64, 70}, Order: 4},
		}}},
	}
	if err := transformMIDI(m, -12, nil, 50, 80, map[int]bool{0: true}, map[int]bool{1: true}); err != nil {
		t.Fatal(err)
	}
	if got := m.Tracks[0].Events[0].Data; got[0] != 48 || got[1] != 40 {
		t.Fatalf("transformed note = %v, want [48 40]", got)
	}
	if got := m.Tracks[0].Events[1].Data[0]; got != 48 {
		t.Fatalf("transposed note-off key = %d, want 48", got)
	}
	if got := m.Tracks[0].Events[2].Data[1]; got != 100 {
		t.Fatalf("unselected channel 1 CC7 = %d, want unchanged 100", got)
	}
	if got := m.Tracks[0].Events[3].Data[1]; got != 72 {
		t.Fatalf("selected channel 2 CC7 = %d, want 72", got)
	}
	if got := m.Tracks[0].Events[4].Data[1]; got != 70 {
		t.Fatalf("unselected channel 2 velocity = %d, want unchanged 70", got)
	}
}

func TestTransformMIDITransposesSelectedChannelsOnly(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 80}, Order: 0},
			{Tick: 10, Status: 0x80, Data: []byte{60, 0}, Order: 1},
			{Tick: 0, Status: 0x95, Data: []byte{72, 90}, Order: 2},
			{Tick: 10, Status: 0x85, Data: []byte{72, 0}, Order: 3},
		}}},
	}
	if err := transformMIDI(m, -12, map[int]bool{5: true}, 100, 100, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := m.Tracks[0].Events[0].Data[0]; got != 60 {
		t.Fatalf("unselected channel note = %d, want unchanged 60", got)
	}
	if got := m.Tracks[0].Events[1].Data[0]; got != 60 {
		t.Fatalf("unselected channel note-off = %d, want unchanged 60", got)
	}
	if got := m.Tracks[0].Events[2].Data[0]; got != 60 {
		t.Fatalf("selected channel note = %d, want 60", got)
	}
	if got := m.Tracks[0].Events[3].Data[0]; got != 60 {
		t.Fatalf("selected channel note-off = %d, want 60", got)
	}
}

func TestTrimMIDIUsesLastEventRatherThanExistingEnd(t *testing.T) {
	m := &MIDI{Tracks: []Track{{Events: []Event{{Tick: 240}}, EndTick: 960}}}
	if err := trimMIDI(m); err != nil {
		t.Fatal(err)
	}
	if got := m.Tracks[0].EndTick; got != 240 {
		t.Fatalf("trimmed end tick = %d, want 240", got)
	}
}

func TestCleanMIDIRemovesEmptyAndNameOnlyTracks(t *testing.T) {
	m := &MIDI{
		Format:   1,
		Division: 480,
		Tracks: []Track{
			{},
			{Events: []Event{{Status: 0xff, MetaType: 0x03, Data: []byte("Empty track")}}},
			{Events: []Event{{Status: 0xff, MetaType: 0x51, Data: []byte{7, 0xa1, 0x20}}}},
			{Events: []Event{{Status: 0x90, Data: []byte{60, 90}}}},
		},
	}
	if err := cleanMIDI(m); err != nil {
		t.Fatal(err)
	}
	if got := len(m.Tracks); got != 2 {
		t.Fatalf("clean track count = %d, want 2", got)
	}
	if m.Tracks[0].Events[0].MetaType != 0x51 {
		t.Fatal("clean removed a track containing tempo data")
	}
	if m.Tracks[1].Events[0].Status != 0x90 {
		t.Fatal("clean removed a track containing a note")
	}
}

func TestCleanMIDIRefusesToRemoveEveryTrack(t *testing.T) {
	m := &MIDI{Tracks: []Track{{}, {Events: []Event{{Status: 0xff, MetaType: 0x03}}}}}
	if err := cleanMIDI(m); err == nil {
		t.Fatal("expected an error when every track is empty")
	}
	if len(m.Tracks) != 2 {
		t.Fatalf("track count after refusal = %d, want 2", len(m.Tracks))
	}
}

func TestFadeMIDIInAndOut(t *testing.T) {
	newMIDI := func() *MIDI {
		return &MIDI{
			Format:   0,
			Division: 480,
			Tracks: []Track{{Events: []Event{
				{Tick: 0, Status: 0x90, Data: []byte{60, 100}, Order: 0},
				{Tick: 960, Status: 0x90, Data: []byte{62, 100}, Order: 1},
				{Tick: 1920, Status: 0x90, Data: []byte{64, 100}, Order: 2},
			}, EndTick: 1920}},
		}
	}
	fadeIn := newMIDI()
	if err := fadeMIDI(fadeIn, "in", 1); err != nil {
		t.Fatal(err)
	}
	if got := fadeIn.Tracks[0].Events[0].Data[1]; got != 1 {
		t.Fatalf("fade-in first velocity = %d, want minimum positive velocity 1", got)
	}
	if got := fadeIn.Tracks[0].Events[1].Data[1]; got != 100 {
		t.Fatalf("fade-in note at 1s = %d, want 100", got)
	}

	fadeOut := newMIDI()
	if err := fadeMIDI(fadeOut, "out", 1); err != nil {
		t.Fatal(err)
	}
	if got := fadeOut.Tracks[0].Events[0].Data[1]; got != 100 {
		t.Fatalf("fade-out first velocity = %d, want 100", got)
	}
	if got := fadeOut.Tracks[0].Events[2].Data[1]; got != 1 {
		t.Fatalf("fade-out final velocity = %d, want minimum positive velocity 1", got)
	}
}

func TestReverseMIDIReversesNoteSpanAndTempo(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0xff, MetaType: 0x51, Data: []byte{7, 0xa1, 0x20}, Order: 0},
			{Tick: 100, Status: 0x90, Data: []byte{60, 91}, Order: 1},
			{Tick: 200, Status: 0x80, Data: []byte{60, 17}, Order: 2},
			{Tick: 200, Status: 0xff, MetaType: 0x51, Data: []byte{0x0f, 0x42, 0x40}, Order: 3},
		}, EndTick: 400}},
	}
	if err := reverseMIDI(m); err != nil {
		t.Fatal(err)
	}
	var noteOn, noteOff uint64
	var startTempo, reverseTempo uint32
	for _, event := range m.Tracks[0].Events {
		if event.Status&0xf0 == 0x90 && event.Data[1] > 0 {
			noteOn = event.Tick
		}
		if event.Status&0xf0 == 0x80 {
			noteOff = event.Tick
		}
		if event.Status == 0xff && event.MetaType == 0x51 {
			tempo := uint32(event.Data[0])<<16 | uint32(event.Data[1])<<8 | uint32(event.Data[2])
			if event.Tick == 0 {
				startTempo = tempo
			} else {
				reverseTempo = tempo
			}
		}
	}
	if noteOn != 200 || noteOff != 300 {
		t.Fatalf("reversed note span = %d-%d, want 200-300", noteOn, noteOff)
	}
	if startTempo != 1_000_000 || reverseTempo != 500_000 {
		t.Fatalf("reversed tempo map = %d then %d, want 1000000 then 500000", startTempo, reverseTempo)
	}
}

func TestCutMIDIClipsNotesCrossingBoundaries(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0xff, MetaType: 0x51, Data: []byte{7, 0xa1, 0x20}, Order: 0},
			{Tick: 480, Status: 0x90, Data: []byte{60, 90}, Order: 1},
			{Tick: 1440, Status: 0x80, Data: []byte{60, 20}, Order: 2},
		}, EndTick: 1920}},
	}
	cut, err := cutMIDI(m, 1, 1.25)
	if err != nil {
		t.Fatal(err)
	}
	var noteOn, noteOff *Event
	for i := range cut.Tracks[0].Events {
		event := &cut.Tracks[0].Events[i]
		if event.Status&0xf0 == 0x90 && event.Data[1] > 0 {
			noteOn = event
		}
		if event.Status&0xf0 == 0x80 {
			noteOff = event
		}
	}
	if noteOn == nil || noteOn.Tick != 0 || noteOn.Data[1] != 90 {
		t.Fatalf("clipped note-on = %#v, want tick 0 velocity 90", noteOn)
	}
	if noteOff == nil || noteOff.Tick != 240 {
		t.Fatalf("clipped note-off = %#v, want tick 240", noteOff)
	}
	if cut.Tracks[0].EndTick != 240 {
		t.Fatalf("cut duration ticks = %d, want 240", cut.Tracks[0].EndTick)
	}
}

func TestNormalizeVolumeScalesPeakAndInitializesChannels(t *testing.T) {
	m := &MIDI{
		Format:   1,
		Division: 480,
		Tracks: []Track{
			{Events: []Event{
				{Tick: 100, Status: 0xb0, Data: []byte{7, 40}, Order: 0},
				{Tick: 200, Status: 0xb0, Data: []byte{7, 80}, Order: 1},
			}},
			{Events: []Event{{Tick: 0, Status: 0x91, Data: []byte{60, 90}, Order: 0}}},
		},
	}
	if err := normalizeVolume(m, 100); err != nil {
		t.Fatal(err)
	}
	if got := m.Tracks[0].Events[0].Data[1]; got != 50 {
		t.Fatalf("normalized first CC7 = %d, want 50", got)
	}
	if got := m.Tracks[0].Events[1].Data[1]; got != 100 {
		t.Fatalf("normalized peak CC7 = %d, want 100", got)
	}
	if !hasCC7AtZero(m.Tracks[0], 0, 50) || !hasCC7AtZero(m.Tracks[0], 1, 100) {
		t.Fatal("expected time-zero volume state for channels with existing volume data")
	}
}

func TestExtractRMID(t *testing.T) {
	m := &MIDI{Format: 0, Division: 480, Tracks: []Track{{EndTick: 0}}}
	midiBytes, err := writeMIDI(m)
	if err != nil {
		t.Fatal(err)
	}
	var chunk bytes.Buffer
	chunk.WriteString("data")
	_ = binary.Write(&chunk, binary.LittleEndian, uint32(len(midiBytes)))
	chunk.Write(midiBytes)
	if len(midiBytes)&1 != 0 {
		chunk.WriteByte(0)
	}
	var rmi bytes.Buffer
	rmi.WriteString("RIFF")
	_ = binary.Write(&rmi, binary.LittleEndian, uint32(4+chunk.Len()))
	rmi.WriteString("RMID")
	rmi.Write(chunk.Bytes())

	extracted, err := extractRMID(rmi.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(extracted, midiBytes) {
		t.Fatal("extracted MIDI data differs from embedded data")
	}
}

func TestFixRepairsMissingEndOfTrack(t *testing.T) {
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 90}, Order: 0},
		}, EndTick: 120}},
	}
	data, err := writeMIDI(m)
	if err != nil {
		t.Fatal(err)
	}
	trackLength := binary.BigEndian.Uint32(data[18:22])
	if trackLength < 4 {
		t.Fatalf("unexpected generated track length %d", trackLength)
	}
	data = data[:len(data)-4]
	binary.BigEndian.PutUint32(data[18:22], trackLength-4)

	parsed, err := parseMIDI(data)
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Tracks[0].HadEndOfTrack {
		t.Fatal("input unexpectedly has an end-of-track marker")
	}
	repaired, err := writeMIDI(parsed)
	if err != nil {
		t.Fatal(err)
	}
	reparsed, err := parseMIDI(repaired)
	if err != nil {
		t.Fatal(err)
	}
	if !reparsed.Tracks[0].HadEndOfTrack {
		t.Fatal("fixed MIDI is missing its end-of-track marker")
	}
}
