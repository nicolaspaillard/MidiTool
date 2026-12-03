package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func runMedley(args []string) error {
	fs := flag.NewFlagSet("medley", flag.ContinueOnError)
	output := fs.String("o", "", "output MIDI filename")
	gap := fs.Float64("gap", 0, "silence between songs, in seconds")
	velocity := fs.Int("velocity", -1, "set positive note-on velocities (0-127)")
	volume := fs.Int("volume", -1, "set/add MIDI channel volume CC7 (0-127)")
	velocityChannelsText := fs.String("velocity-channels", "", "channels for velocity: list, ranges, or all existing channels")
	volumeChannelsText := fs.String("volume-channels", "", "channels for volume: list, ranges, or all existing channels")
	channelsText := fs.String("channels", "", "legacy alias for --velocity-channels")
	velocityMapText := fs.String("velocity-map", "", "per-channel velocities, e.g. 1=127,2=90")
	volumeMapText := fs.String("volume-map", "", "per-channel volumes, e.g. 1=127,2=90")
	force := fs.Bool("force", false, "overwrite the output file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *output == "" {
		return errors.New("specify an output with -o")
	}
	if *gap < 0 || *gap > 86400 {
		return errors.New("--gap must be between 0 and 86400 seconds")
	}
	editOptions, err := parseMIDIEditOptions(*velocity, *volume, *velocityChannelsText, *volumeChannelsText, *channelsText, *velocityMapText, *volumeMapText)
	if err != nil {
		return err
	}
	inputs, err := expandInputs(fs.Args())
	if err != nil {
		return err
	}
	if len(inputs) < 2 {
		return errors.New("a medley requires at least two input MIDI files")
	}
	outputAbs, err := filepath.Abs(*output)
	if err != nil {
		return err
	}
	for _, input := range inputs {
		inputAbs, err := filepath.Abs(input)
		if err != nil {
			return err
		}
		if strings.EqualFold(filepath.Clean(inputAbs), filepath.Clean(outputAbs)) {
			return errors.New("medley output must not overwrite an input file")
		}
	}
	if !*force {
		if _, err := os.Stat(*output); err == nil {
			return fmt.Errorf("output already exists: %s (use --force to overwrite)", *output)
		} else if !os.IsNotExist(err) {
			return fmt.Errorf("cannot check output %s: %w", *output, err)
		}
	}

	songs := make([]*MIDI, 0, len(inputs))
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
		songs = append(songs, midi)
	}

	joined, err := joinMedley(songs, *gap)
	if err != nil {
		return err
	}
	data, err := writeMIDI(joined)
	if err != nil {
		return err
	}
	if err := writeFileAtomically(*output, data); err != nil {
		return fmt.Errorf("writing %s: %w", *output, err)
	}
	fmt.Println(*output)
	return nil
}
