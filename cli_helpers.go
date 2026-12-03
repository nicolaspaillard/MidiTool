package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func parseChannelSet(value string) (map[int]bool, error) {
	if value == "" {
		return nil, nil
	}
	if strings.EqualFold(strings.TrimSpace(value), "all") {
		return nil, nil
	}
	result := make(map[int]bool)
	for _, item := range strings.Split(value, ",") {
		item = strings.TrimSpace(item)
		parts := strings.Split(item, "-")
		if len(parts) == 1 {
			channel, err := parseChannelNumber(item)
			if err != nil {
				return nil, err
			}
			result[channel-1] = true
			continue
		}
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid MIDI channel range %q (use e.g. 1-4)", item)
		}
		first, err := parseChannelNumber(strings.TrimSpace(parts[0]))
		if err != nil {
			return nil, err
		}
		last, err := parseChannelNumber(strings.TrimSpace(parts[1]))
		if err != nil {
			return nil, err
		}
		if first > last {
			return nil, fmt.Errorf("invalid MIDI channel range %q (start must not exceed end)", item)
		}
		for channel := first; channel <= last; channel++ {
			result[channel-1] = true
		}
	}
	if len(result) == 0 {
		return nil, errors.New("channel list must contain at least one MIDI channel")
	}
	return result, nil
}

func parseChannelNumber(value string) (int, error) {
	channel, err := strconv.Atoi(value)
	if err != nil || channel < 1 || channel > 16 {
		return 0, fmt.Errorf("invalid MIDI channel %q (use 1-16)", value)
	}
	return channel, nil
}

func parseChannelValueMap(value string, minimum int, label string) (map[int]byte, error) {
	result := make(map[int]byte)
	if strings.TrimSpace(value) == "" {
		return result, nil
	}
	for _, entry := range strings.Split(value, ",") {
		parts := strings.SplitN(strings.TrimSpace(entry), "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid %s entry %q (use channel=value)", label, entry)
		}
		channel, err := parseChannelNumber(strings.TrimSpace(parts[0]))
		if err != nil {
			return nil, err
		}
		level, err := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err != nil || level < minimum || level > 127 {
			return nil, fmt.Errorf("invalid %s value in %q (use %d-127)", label, entry, minimum)
		}
		if _, exists := result[channel-1]; exists {
			return nil, fmt.Errorf("duplicate %s channel %d", label, channel)
		}
		result[channel-1] = byte(level)
	}
	return result, nil
}

func parseMIDIEditOptions(velocity, volume int, velocityChannelsText, volumeChannelsText, legacyChannelsText, velocityMapText, volumeMapText string) (MIDIEditOptions, error) {
	if velocity < -1 || velocity > 127 || volume < -1 || volume > 127 {
		return MIDIEditOptions{}, errors.New("velocity and volume values must be between 0 and 127")
	}
	if velocity == 0 {
		return MIDIEditOptions{}, errors.New("velocity must be between 1 and 127; zero means note-off in MIDI")
	}
	if legacyChannelsText != "" && velocityChannelsText != "" {
		return MIDIEditOptions{}, errors.New("use either --channels or --velocity-channels, not both")
	}
	if legacyChannelsText != "" {
		velocityChannelsText = legacyChannelsText
	}

	options := MIDIEditOptions{Velocity: velocity, Volume: volume}
	var err error
	options.VelocityChannels, err = parseChannelSet(velocityChannelsText)
	if err != nil {
		return MIDIEditOptions{}, fmt.Errorf("--velocity-channels: %w", err)
	}
	options.VolumeChannels, err = parseChannelSet(volumeChannelsText)
	if err != nil {
		return MIDIEditOptions{}, fmt.Errorf("--volume-channels: %w", err)
	}
	options.VelocityByChannel, err = parseChannelValueMap(velocityMapText, 1, "velocity-map")
	if err != nil {
		return MIDIEditOptions{}, err
	}
	options.VolumeByChannel, err = parseChannelValueMap(volumeMapText, 0, "volume-map")
	if err != nil {
		return MIDIEditOptions{}, err
	}
	if velocity == -1 && len(options.VelocityByChannel) == 0 && (velocityChannelsText != "" || legacyChannelsText != "") {
		return MIDIEditOptions{}, errors.New("velocity channel selection requires --velocity or --velocity-map")
	}
	if volume == -1 && len(options.VolumeByChannel) == 0 && volumeChannelsText != "" {
		return MIDIEditOptions{}, errors.New("--volume-channels requires --volume or --volume-map")
	}
	if velocity != -1 && velocityChannelsText != "" && strings.EqualFold(strings.TrimSpace(velocityChannelsText), "all") {
		options.VelocityChannels = nil
	}
	if volume != -1 && volumeChannelsText != "" && strings.EqualFold(strings.TrimSpace(volumeChannelsText), "all") {
		options.VolumeChannels = nil
	}
	for channel := range options.VelocityByChannel {
		if options.VelocityChannels != nil && !options.VelocityChannels[channel] {
			return MIDIEditOptions{}, fmt.Errorf("velocity-map channel %d is outside --velocity-channels", channel+1)
		}
	}
	for channel := range options.VolumeByChannel {
		if options.VolumeChannels != nil && !options.VolumeChannels[channel] {
			return MIDIEditOptions{}, fmt.Errorf("volume-map channel %d is outside --volume-channels", channel+1)
		}
	}
	return options, nil
}

func hasMIDIEdit(options MIDIEditOptions) bool {
	return options.Velocity >= 0 || options.Volume >= 0 ||
		len(options.VelocityByChannel) > 0 || len(options.VolumeByChannel) > 0
}

func expandInputs(args []string) ([]string, error) {
	if len(args) == 0 {
		return nil, errors.New("specify at least one MIDI input")
	}
	var result []string
	seen := make(map[string]bool)
	for _, arg := range args {
		matches, err := filepath.Glob(arg)
		if err != nil {
			return nil, fmt.Errorf("invalid input pattern %q: %w", arg, err)
		}
		if len(matches) == 0 {
			if _, err := os.Stat(arg); err != nil {
				return nil, fmt.Errorf("input not found: %s", arg)
			}
			matches = []string{arg}
		}
		for _, match := range matches {
			info, err := os.Stat(match)
			if err != nil {
				return nil, fmt.Errorf("cannot access %s: %w", match, err)
			}
			if info.IsDir() {
				return nil, fmt.Errorf("input is a directory: %s", match)
			}
			abs, err := filepath.Abs(match)
			if err != nil {
				return nil, err
			}
			key := strings.ToLower(filepath.Clean(abs))
			if !seen[key] {
				seen[key] = true
				result = append(result, match)
			}
		}
	}
	return result, nil
}

func writeFileAtomically(path string, data []byte) error {
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".miditool-*.tmp")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(data); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}
