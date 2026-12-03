package main

import (
	"errors"
	"fmt"
	"os"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return errors.New("missing command")
	}

	switch args[0] {
	case "edit":
		return runEdit(args[1:])
	case "transpose":
		return runTranspose(args[1:])
	case "cut":
		return runCut(args[1:])
	case "medley":
		return runMedley(args[1:])
	case "fix":
		return runFix(args[1:])
	case "trim":
		return runTrim(args[1:])
	case "fade":
		return runFade(args[1:])
	case "split":
		return runSplit(args[1:])
	case "program":
		return runProgram(args[1:])
	case "notes":
		return runNotes(args[1:])
	case "volume":
		return runVolume(args[1:])
	case "clean":
		return runClean(args[1:])
	case "help", "-h", "--help":
		printUsage()
		return nil
	default:
		printUsage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func printUsage() {
	fmt.Fprintln(os.Stderr, `MidiTool - standalone MIDI command-line utilities

Commands:
	  edit                  edit velocity, volume, or track names
	  transpose             transpose notes or scale velocity/volume
	  cut                   extract a time range to a new MIDI file
	  medley                join songs into a sequential medley
	  fix                   validate, normalize, repair EOT, extract RMID
	  trim                  remove trailing silence
	  fade                  fade the MIDI song in or out
	  split                 move selected notes to another MIDI channel
	  program               set General MIDI programs by channel
	  notes                 list MIDI notes in a human-readable format
	  volume                normalize channel volume
	  clean                 remove empty MIDI tracks

	Run "MidiTool.exe <command> --help" for command options.`)
}
