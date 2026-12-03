package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEditOverwritesInputByDefault(t *testing.T) {
	input := writeTestMIDI(t, filepath.Join(t.TempDir(), "song.mid"))
	if err := run([]string{"edit", "--rename-track", "1=Lead", input}); err != nil {
		t.Fatal(err)
	}
	updated, err := readMIDIFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := getTrackName(updated.Tracks[0]); got != "Lead" {
		t.Fatalf("input track name = %q, want Lead", got)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(input), "song.edited.mid")); !os.IsNotExist(err) {
		t.Fatalf("unexpected default copy output; stat error = %v", err)
	}
}

func TestEditOutputPathPreservesInput(t *testing.T) {
	dir := t.TempDir()
	input := writeTestMIDI(t, filepath.Join(dir, "song.mid"))
	output := filepath.Join(dir, "renamed.mid")
	if err := run([]string{"edit", "--rename-track", "1=Lead", "-o", output, input}); err != nil {
		t.Fatal(err)
	}
	original, err := readMIDIFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := getTrackName(original.Tracks[0]); got != "" {
		t.Fatalf("input track name = %q, want unchanged", got)
	}
	renamed, err := readMIDIFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if got := getTrackName(renamed.Tracks[0]); got != "Lead" {
		t.Fatalf("output track name = %q, want Lead", got)
	}
}

func TestEditOutputPathRequiresPermissionToOverwrite(t *testing.T) {
	dir := t.TempDir()
	input := writeTestMIDI(t, filepath.Join(dir, "song.mid"))
	output := filepath.Join(dir, "existing.mid")
	existing := []byte("leave this file unchanged")
	if err := os.WriteFile(output, existing, 0600); err != nil {
		t.Fatal(err)
	}
	err := run([]string{"edit", "--rename-track", "1=Lead", "-o", output, input})
	if err == nil {
		t.Fatal("expected an error when output already exists")
	}
	got, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(existing) {
		t.Fatal("existing output was changed without --force")
	}
}

func TestEditOutputPathRequiresOneInput(t *testing.T) {
	dir := t.TempDir()
	input1 := writeTestMIDI(t, filepath.Join(dir, "one.mid"))
	input2 := writeTestMIDI(t, filepath.Join(dir, "two.mid"))
	err := run([]string{"edit", "--rename-track", "1=Lead", "-o", filepath.Join(dir, "out.mid"), input1, input2})
	if err == nil {
		t.Fatal("expected an error when --output is used with multiple inputs")
	}
}

func TestLegacyCommandNamesAreNotAliases(t *testing.T) {
	legacyNames := []string{
		"tran", "miditran", "midicut", "cat", "midicat",
		"midifix", "miditrim", "midifade", "rev", "midirev",
		"vol", "midivol",
	}
	for _, name := range legacyNames {
		t.Run(name, func(t *testing.T) {
			err := run([]string{name})
			if err == nil || !strings.Contains(err.Error(), "unknown command") {
				t.Fatalf("run(%q) error = %v, want unknown command", name, err)
			}
		})
	}
}

func TestRemovedCommandsAreUnavailable(t *testing.T) {
	for _, name := range []string{"decay", "reverse"} {
		t.Run(name, func(t *testing.T) {
			err := run([]string{name})
			if err == nil || !strings.Contains(err.Error(), "unknown command") {
				t.Fatalf("run(%q) error = %v, want unknown command", name, err)
			}
		})
	}
}

func TestTransposeOverwritesInputByDefault(t *testing.T) {
	input := writeTestMIDIWithNotes(t, filepath.Join(t.TempDir(), "song.mid"))
	if err := run([]string{"transpose", "--velocity-scale", "200", input}); err != nil {
		t.Fatal(err)
	}
	updated, err := readMIDIFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := findFirstNoteVelocity(updated); got != 127 {
		t.Fatalf("updated note velocity = %d, want 127", got)
	}
}

func TestTransposeCanSelectChannels(t *testing.T) {
	input := filepath.Join(t.TempDir(), "song.mid")
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{Events: []Event{
			{Tick: 0, Status: 0x90, Data: []byte{60, 80}},
			{Tick: 10, Status: 0x95, Data: []byte{72, 90}},
		}}},
	}
	data, err := writeMIDI(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"transpose", "--transpose", "-12", "--transpose-channels", "6", input}); err != nil {
		t.Fatal(err)
	}
	updated, err := readMIDIFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := updated.Tracks[0].Events[0].Data[0]; got != 60 {
		t.Fatalf("unselected channel note = %d, want 60", got)
	}
	if got := updated.Tracks[0].Events[1].Data[0]; got != 60 {
		t.Fatalf("selected channel note = %d, want 60", got)
	}
}

func TestTransposeOutputPathPreservesInput(t *testing.T) {
	dir := t.TempDir()
	input := writeTestMIDIWithNotes(t, filepath.Join(dir, "song.mid"))
	output := filepath.Join(dir, "transposed.mid")
	if err := run([]string{"transpose", "--velocity-scale", "200", "-o", output, input}); err != nil {
		t.Fatal(err)
	}
	original, err := readMIDIFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := findFirstNoteVelocity(original); got != 64 {
		t.Fatalf("input note velocity = %d, want 64", got)
	}
	transposed, err := readMIDIFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if got := findFirstNoteVelocity(transposed); got != 127 {
		t.Fatalf("output note velocity = %d, want 127", got)
	}
}

func TestCutOverwritesByDefaultAndSupportsSeparateOutput(t *testing.T) {
	dir := t.TempDir()
	input := writeTestMIDIWithNotes(t, filepath.Join(dir, "song.mid"))
	if err := run([]string{"cut", "--start", "0", "--end", "0.25", input}); err != nil {
		t.Fatal(err)
	}
	cutInPlace, err := readMIDIFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if got := cutInPlace.Tracks[0].EndTick; got >= 480 {
		t.Fatalf("in-place cut end tick = %d, want less than 480", got)
	}

	separateInput := writeTestMIDIWithNotes(t, filepath.Join(dir, "separate-source.mid"))
	output := filepath.Join(dir, "excerpt.mid")
	if err := run([]string{"cut", "--start", "0", "--end", "0.25", "-o", output, separateInput}); err != nil {
		t.Fatal(err)
	}
	original, err := readMIDIFile(separateInput)
	if err != nil {
		t.Fatal(err)
	}
	if got := original.Tracks[0].EndTick; got != 480 {
		t.Fatalf("source end tick = %d, want 480", got)
	}
}

func TestCleanOverwritesByDefaultAndSupportsSeparateOutput(t *testing.T) {
	writeFixture := func(path string) {
		t.Helper()
		m := &MIDI{
			Format:   1,
			Division: 480,
			Tracks: []Track{
				{Events: []Event{{Status: 0xff, MetaType: 0x03, Data: []byte("Empty")}}},
				{Events: []Event{
					{Status: 0x90, Data: []byte{60, 64}},
					{Tick: 480, Status: 0x80, Data: []byte{60, 0}},
				}, EndTick: 480},
			},
		}
		data, err := writeMIDI(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}

	dir := t.TempDir()
	input := filepath.Join(dir, "song.mid")
	writeFixture(input)
	if err := run([]string{"clean", input}); err != nil {
		t.Fatal(err)
	}
	cleaned, err := readMIDIFile(input)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleaned.Tracks) != 1 {
		t.Fatalf("in-place clean track count = %d, want 1", len(cleaned.Tracks))
	}

	separateInput := filepath.Join(dir, "source.mid")
	output := filepath.Join(dir, "cleaned.mid")
	writeFixture(separateInput)
	if err := run([]string{"clean", "-o", output, separateInput}); err != nil {
		t.Fatal(err)
	}
	original, err := readMIDIFile(separateInput)
	if err != nil {
		t.Fatal(err)
	}
	if len(original.Tracks) != 2 {
		t.Fatalf("source track count = %d, want 2", len(original.Tracks))
	}
	cleaned, err = readMIDIFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleaned.Tracks) != 1 {
		t.Fatalf("separate output track count = %d, want 1", len(cleaned.Tracks))
	}
}

func TestSimpleCommandNamesAreRecognized(t *testing.T) {
	commandNames := []string{
		"edit", "transpose", "cut", "medley", "fix",
		"trim", "fade", "volume", "clean",
	}
	for _, name := range commandNames {
		t.Run(name, func(t *testing.T) {
			err := run([]string{name, "--help"})
			if err == nil || !strings.Contains(err.Error(), "help requested") {
				t.Fatalf("run(%q, --help) error = %v, want command help", name, err)
			}
		})
	}
}

func writeTestMIDI(t *testing.T, path string) string {
	t.Helper()
	m := &MIDI{Format: 0, Division: 480, Tracks: []Track{{EndTick: 0}}}
	data, err := writeMIDI(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeTestMIDIWithNotes(t *testing.T, path string) string {
	t.Helper()
	m := &MIDI{
		Format:   0,
		Division: 480,
		Tracks: []Track{{
			Events: []Event{
				{Status: 0x90, Data: []byte{60, 64}},
				{Tick: 480, Status: 0x80, Data: []byte{60, 0}},
			},
			EndTick: 480,
		}},
	}
	data, err := writeMIDI(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func findFirstNoteVelocity(m *MIDI) byte {
	for _, track := range m.Tracks {
		for _, event := range track.Events {
			if event.Status&0xf0 == 0x90 && len(event.Data) == 2 && event.Data[1] > 0 {
				return event.Data[1]
			}
		}
	}
	return 0
}

func getTrackName(track Track) string {
	for _, event := range track.Events {
		if event.Status == 0xff && event.MetaType == 0x03 {
			return string(event.Data)
		}
	}
	return ""
}
