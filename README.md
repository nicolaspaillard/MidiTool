# MidiTool

MidiTool is a standalone Go command-line utility for editing and arranging MIDI files. It has no external runtime dependencies; each platform release is a single executable.

Run commands from the folder containing `MidiTool.exe`:

```powershell
.\MidiTool.exe help
.\MidiTool.exe <command> --help
```

Single-input commands overwrite their input by default. Use `-o` / `--output` to write to a separate path; if that destination already exists, add `--force`. `medley` always requires `-o` because it combines multiple files.

Only the command names in the table are accepted; the former `midi...` command spellings are not aliases.

Input paths may be quoted and may include wildcards such as `".\Midis\*.mid"`.

## Commands

| Command     | Purpose                                                       |
| ----------- | ------------------------------------------------------------- |
| `edit`      | Set note velocity and/or channel volume; rename tracks        |
| `transpose` | Scale velocity and volume; transpose all or selected channels |
| `cut`       | Extract one time range                                        |
| `medley`    | Join two or more songs sequentially                           |
| `fix`       | Validate and rewrite MIDI; extract MIDI from RMID             |
| `trim`      | Remove trailing time after the last event                     |
| `fade`      | Fade a MIDI song in or out by scaling note velocities         |
| `reverse`   | Reverse note timing and timed events                          |
| `volume`    | Normalize CC7 channel volume                                  |
| `clean`     | Remove empty tracks                                           |

## Edit velocity, volume, and track names

`edit` changes positive note-on velocities and CC7 volume events. By default, velocity and volume edits apply to all MIDI channels present in the file. They operate by **channel**, not by track: tracks may contain or share channels.

```powershell
# Set note velocity and channel volume to maximum; replaces Song.mid
.\MidiTool.exe edit --velocity 127 --volume 127 ".\Midis\Song.mid"

# Preserve the input by writing one output file
.\MidiTool.exe edit --velocity 127 --volume 127 -o ".\Midis\Song.max.mid" ".\Midis\Song.mid"

# Make a suffixed copy; useful for a batch of inputs
.\MidiTool.exe edit --velocity 127 --volume 127 --suffix .max ".\Midis\Song.mid"
```

Use `--velocity-channels` and `--volume-channels` to select channels independently. Values are 1–16; provide a comma-separated list, range, or `all`. A selected channel must exist in the file.

```powershell
# Max velocity on channels 1 and 2; set volume only on channel 3
.\MidiTool.exe edit --velocity 127 --velocity-channels 1,2 --volume 90 --volume-channels 3 ".\Midis\Song.mid"

# Set different values per channel
.\MidiTool.exe edit --velocity-map 1=127,2=100 --volume-map 1=127,2=90 ".\Midis\Song.mid"
```

`--velocity-map` and `--volume-map` accept `channel=value` entries and take precedence over a shared value for mapped channels. Velocity targets are 1–127; zero is reserved for MIDI note-off. Volume targets are 0–127. Volume sets existing CC7 events and adds an initial CC7 event when a selected channel has none at tick zero. Unused channels are not modified. `--channels` is a legacy alias for `--velocity-channels`.

Rename tracks by their 1-based position in the file. Repeat `--rename-track` for multiple tracks; `--track-name` is an alias. Renaming overwrites the input by default, just like other `edit` operations:

```powershell
.\MidiTool.exe edit --rename-track 1=Melody --rename-track 2=Countermelody ".\Midis\Song.mid"
.\MidiTool.exe edit --rename-track 1=Melody -o ".\Midis\Song.renamed.mid" ".\Midis\Song.mid"
```

### `edit` output options

- With no output option, `edit` replaces each input.
- `-o` / `--output` writes to the specified path and requires exactly one input.
- `--suffix .name` writes copies beside the inputs, such as `Song.name.mid`.
- `--in-place` explicitly requests replacement and cannot be combined with `-o` or `--suffix`.
- Existing separate output files are refused unless `--force` is supplied.

## Transform velocity, volume, and pitch

`transpose` scales note velocities and CC7 volume by percentages and transposes notes by semitones. Scaling is applied to all existing channels by default. Transposition applies to all channels unless `--transpose-channels` selects specific channels. The three channel selectors can be used independently.

```powershell
.\MidiTool.exe transpose --transpose -12 --velocity-scale 125 --velocity-channels 1,2 --volume-scale 90 --volume-channels 3 ".\Midis\Song.mid"

# Lower only channel 6 by one octave and soften its note velocities
.\MidiTool.exe transpose --transpose -12 --transpose-channels 6 --velocity-scale 75 --velocity-channels 6 ".\Midis\Song.mid"
```

Scale percentages range from 0 to 1000; 100 leaves values unchanged. Transposition is in semitones, from -127 to 127. Results that would move selected notes outside MIDI's 0–127 note range are rejected. Channel selectors accept 1–16, lists, ranges, or `all`; a selected channel must exist in the file. The input is replaced by default. Use `-o` / `--output` for one input, or use `--force` if that separate output already exists. `--channels` is an alias for `--velocity-channels`.

```powershell
# Preserve the input by writing the transformed MIDI elsewhere
.\MidiTool.exe transpose --transpose -12 -o ".\Midis\Song.lower.mid" ".\Midis\Song.mid"
```

## Cut a section

`cut` extracts a single input's time range in seconds. Note events crossing the cut boundaries are clipped, and active notes and channel state are carried into the excerpt.

```powershell
# Replace Song.mid with the extracted section
.\MidiTool.exe cut --start 12 --end 28 ".\Midis\Song.mid"

# Preserve Song.mid by writing the excerpt to another file
.\MidiTool.exe cut --start 12 --end 28 -o ".\Midis\Excerpt.mid" ".\Midis\Song.mid"
```

With no `-o`, the cut replaces the input. Specify `-o` to preserve the original; use `--force` if that separate output already exists. Format 2 MIDI is not supported.

## Create a sequential medley

`medley` joins at least two input files in the order supplied. `-o` is required. `--gap` adds silence between songs in seconds and defaults to zero. The result is MIDI format 1 at 120 BPM; source tempos are converted to preserve playback timing.

```powershell
.\MidiTool.exe medley -o ".\Midis\My Medley.mid" --gap 0.5 `
  ".\Midis\Song One.mid" ".\Midis\Song Two.mid" ".\Midis\Song Three.mid"

# Optional velocity/volume edits are applied to each source before joining
.\MidiTool.exe medley -o ".\Midis\Max Medley.mid" --velocity 127 --volume 127 `
  ".\Midis\Song One.mid" ".\Midis\Song Two.mid"
```

The output cannot be one of the inputs. Use `--force` to replace an existing medley output. Format 2 and SMPTE-timed inputs are not supported.

## Repair or extract MIDI

`fix` parses and rewrites valid standard MIDI files, normalizing the file representation and writing an end-of-track marker. It also extracts the embedded MIDI data from RIFF RMID (`.rmi`) files. It reports malformed event data rather than guessing how to repair it. Standard MIDI inputs are replaced by default. RMID input is replaced with the extracted MIDI data; use `-o` with a `.mid` path if you want a standard MIDI extension.

```powershell
.\MidiTool.exe fix ".\Midis\Song.mid"
.\MidiTool.exe fix ".\Midis\Embedded Song.rmi"

# Extract RMID to a file with the standard .mid extension
.\MidiTool.exe fix -o ".\Midis\Embedded Song.mid" ".\Midis\Embedded Song.rmi"
```

Use `-o` / `--output` to write to a separate path (one input only); add `--force` if it already exists.

## Trim, fade, reverse, and normalize volume

These commands replace their input by default. Use `-o` / `--output` to preserve the input and write to a separate path (one input only); use `--force` if that path already exists.

```powershell
# Remove trailing time after the last MIDI event
.\MidiTool.exe trim ".\Midis\Song.mid"

# Fade in over the first 4 seconds, or fade out over the final 4 seconds
.\MidiTool.exe fade --direction in --duration 4 ".\Midis\Song.mid"
.\MidiTool.exe fade --direction out --duration 4 ".\Midis\Song.mid"

# Reverse note timing and timed events
.\MidiTool.exe reverse ".\Midis\Song.mid"

# Scale CC7 volume so its peak reaches 127
.\MidiTool.exe volume --target 127 ".\Midis\Song.mid"
```

`trim` removes trailing time after the last event. `fade` scales note-on velocities; it changes MIDI data, not rendered audio. `--direction` is `in` or `out` (default `out`) and `--duration` is required in seconds. `reverse` reverses note timing and timed events while keeping track names at the start. `volume --target` accepts 0–127 (default 127); it normalizes CC7 values to the peak target and adds initial CC7 values for channels that need them. Cut, fade, and reverse do not support format 2 MIDI.

## Remove empty tracks

`clean` removes tracks with no events other than an optional track-name event. Tracks containing notes, channel messages, tempo changes, lyrics, or other MIDI events are kept. It refuses to remove every track from a file.

```powershell
# Remove empty tracks in place
.\MidiTool.exe clean ".\Midis\Song.mid"

# Preserve the input
.\MidiTool.exe clean -o ".\Midis\Song.cleaned.mid" ".\Midis\Song.mid"
```

Like other single-input commands, `clean` overwrites its input by default. `-o` / `--output` requires one input; use `--force` to replace an existing separate output.

## Build and test

Run these commands from `MidiTool\`:

```powershell
go test .
go vet .
go build -trimpath -ldflags="-s -w" -o MidiTool.exe .
```

This builds `MidiTool.exe` in the project folder. It does not use or depend on any executable outside the MidiTool project.
