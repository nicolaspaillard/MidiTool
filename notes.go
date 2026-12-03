package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
)

type readableNote struct {
	track    int
	channel  int
	pitch    int
	velocity byte
	start    uint64
	end      uint64
}

func runNotes(args []string) error {
	fs := flag.NewFlagSet("notes", flag.ContinueOnError)
	summary := fs.Bool("summary", false, "show note counts by channel and pitch")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(fs.Args()) != 1 {
		return errors.New("notes requires exactly one MIDI input")
	}

	m, err := readMIDIFile(fs.Args()[0])
	if err != nil {
		return err
	}
	notes := collectReadableNotes(m)
	if *summary {
		return writeNoteSummary(os.Stdout, notes)
	}
	tempoMap, err := buildTempoMap(m)
	if err != nil {
		return err
	}
	return writeNoteDetails(os.Stdout, notes, tempoMap, m.Division)
}

func collectReadableNotes(m *MIDI) []readableNote {
	notes := make([]readableNote, 0)
	for ti, track := range m.Tracks {
		trackEnd := track.EndTick
		for _, event := range track.Events {
			if event.Tick > trackEnd {
				trackEnd = event.Tick
			}
		}
		for channel := 0; channel < 16; channel++ {
			for _, note := range collectSplitNotes(&track, channel, trackEnd) {
				notes = append(notes, readableNote{
					track:    ti + 1,
					channel:  channel + 1,
					pitch:    note.pitch,
					velocity: note.velocity,
					start:    note.start,
					end:      note.end,
				})
			}
		}
	}
	sort.SliceStable(notes, func(i, j int) bool {
		if notes[i].start != notes[j].start {
			return notes[i].start < notes[j].start
		}
		if notes[i].track != notes[j].track {
			return notes[i].track < notes[j].track
		}
		if notes[i].channel != notes[j].channel {
			return notes[i].channel < notes[j].channel
		}
		return notes[i].pitch < notes[j].pitch
	})
	return notes
}

func writeNoteDetails(w io.Writer, notes []readableNote, tempoMap []tempoPoint, division uint16) error {
	if _, err := fmt.Fprintf(w, "MIDI notes: %d\n", len(notes)); err != nil {
		return err
	}
	for _, note := range notes {
		startUS, err := tickToUS(note.start, tempoMap, division)
		if err != nil {
			return err
		}
		endUS, err := tickToUS(note.end, tempoMap, division)
		if err != nil {
			return err
		}
		if endUS < startUS {
			return errors.New("note end precedes its start")
		}
		if _, err := fmt.Fprintf(
			w,
			"%s  track %d  ch %d  %s (%d)  velocity %d  duration %.3fs  ticks %d-%d\n",
			formatNoteTime(startUS),
			note.track,
			note.channel,
			midiPitchName(note.pitch),
			note.pitch,
			note.velocity,
			float64(endUS-startUS)/1_000_000,
			note.start,
			note.end,
		); err != nil {
			return err
		}
	}
	return nil
}

type noteSummaryKey struct {
	channel int
	pitch   int
}

type noteSummaryEntry struct {
	key   noteSummaryKey
	count int
}

func writeNoteSummary(w io.Writer, notes []readableNote) error {
	counts := make(map[noteSummaryKey]int)
	for _, note := range notes {
		counts[noteSummaryKey{channel: note.channel, pitch: note.pitch}]++
	}
	entries := make([]noteSummaryEntry, 0, len(counts))
	for key, count := range counts {
		entries = append(entries, noteSummaryEntry{key: key, count: count})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].count != entries[j].count {
			return entries[i].count > entries[j].count
		}
		if entries[i].key.channel != entries[j].key.channel {
			return entries[i].key.channel < entries[j].key.channel
		}
		return entries[i].key.pitch < entries[j].key.pitch
	})
	if _, err := fmt.Fprintf(w, "MIDI note summary: %d notes\n", len(notes)); err != nil {
		return err
	}
	for _, entry := range entries {
		if _, err := fmt.Fprintf(
			w,
			"ch %d  %s (%d): %d notes\n",
			entry.key.channel,
			midiPitchName(entry.key.pitch),
			entry.key.pitch,
			entry.count,
		); err != nil {
			return err
		}
	}
	return nil
}

func midiPitchName(pitch int) string {
	names := [...]string{"C", "C#", "D", "D#", "E", "F", "F#", "G", "G#", "A", "A#", "B"}
	return fmt.Sprintf("%s%d", names[pitch%12], pitch/12-1)
}

func formatNoteTime(us uint64) string {
	totalSeconds := us / 1_000_000
	milliseconds := us % 1_000_000 / 1_000
	return fmt.Sprintf("%02d:%02d.%03d", totalSeconds/60, totalSeconds%60, milliseconds)
}
