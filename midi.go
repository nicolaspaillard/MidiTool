package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"os"
	"sort"
)

const (
	maxVLQ        = uint64(0x0fffffff)
	medleyPPQN    = uint16(960)
	defaultTempo  = uint32(500000)
	maxTrackBytes = uint64(math.MaxUint32)
)

type Event struct {
	Tick     uint64
	Status   byte
	MetaType byte
	Data     []byte
	Order    int
}

type Track struct {
	Events        []Event
	EndTick       uint64
	HadEndOfTrack bool
}

type MIDI struct {
	Format   uint16
	Division uint16
	Tracks   []Track
}

type MIDIEditOptions struct {
	Velocity          int
	Volume            int
	VelocityChannels  map[int]bool
	VolumeChannels    map[int]bool
	VelocityByChannel map[int]byte
	VolumeByChannel   map[int]byte
}

func readMIDIFile(path string) (*MIDI, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseMIDI(data)
}

func parseMIDI(data []byte) (*MIDI, error) {
	if len(data) < 14 || string(data[:4]) != "MThd" {
		return nil, errors.New("not a standard MIDI file")
	}
	headerLength := binary.BigEndian.Uint32(data[4:8])
	if headerLength < 6 || uint64(8)+uint64(headerLength) > uint64(len(data)) {
		return nil, errors.New("invalid MIDI header length")
	}
	m := &MIDI{
		Format:   binary.BigEndian.Uint16(data[8:10]),
		Division: binary.BigEndian.Uint16(data[12:14]),
	}
	trackCount := binary.BigEndian.Uint16(data[10:12])
	if m.Format > 2 {
		return nil, fmt.Errorf("unsupported MIDI format %d", m.Format)
	}
	if m.Format == 0 && trackCount != 1 {
		return nil, errors.New("MIDI format 0 must contain exactly one track")
	}
	if m.Division == 0 || m.Division&0x8000 != 0 {
		return nil, errors.New("SMPTE time division is not supported")
	}
	pos := int(8 + headerLength)
	m.Tracks = make([]Track, 0, trackCount)
	for i := 0; i < int(trackCount); i++ {
		if pos+8 > len(data) || string(data[pos:pos+4]) != "MTrk" {
			return nil, fmt.Errorf("missing MIDI track chunk %d", i+1)
		}
		length := binary.BigEndian.Uint32(data[pos+4 : pos+8])
		pos += 8
		if uint64(length) > uint64(len(data)-pos) {
			return nil, fmt.Errorf("track %d exceeds file length", i+1)
		}
		track, err := parseTrack(data[pos : pos+int(length)])
		if err != nil {
			return nil, fmt.Errorf("track %d: %w", i+1, err)
		}
		m.Tracks = append(m.Tracks, track)
		pos += int(length)
	}
	if pos != len(data) {
		return nil, errors.New("unexpected data after MIDI track chunks")
	}
	return m, nil
}

func parseTrack(data []byte) (Track, error) {
	var track Track
	var tick uint64
	var running byte
	order := 0
	for pos := 0; pos < len(data); {
		delta, next, err := readVLQ(data, pos)
		if err != nil {
			return Track{}, err
		}
		pos = next
		if tick > math.MaxUint64-delta {
			return Track{}, errors.New("event time overflow")
		}
		tick += delta
		if pos >= len(data) {
			return Track{}, io.ErrUnexpectedEOF
		}

		first := data[pos]
		status := first
		firstData := false
		if first < 0x80 {
			if running == 0 {
				return Track{}, errors.New("data byte without running status")
			}
			status = running
			firstData = true
		} else {
			pos++
		}

		switch {
		case status >= 0x80 && status <= 0xef:
			running = status
			count := 2
			if status&0xf0 == 0xc0 || status&0xf0 == 0xd0 {
				count = 1
			}
			payload := make([]byte, count)
			if firstData {
				payload[0] = first
				pos++
				if count > 1 {
					if pos >= len(data) {
						return Track{}, io.ErrUnexpectedEOF
					}
					payload[1] = data[pos]
					pos++
				}
			} else {
				if pos+count > len(data) {
					return Track{}, io.ErrUnexpectedEOF
				}
				copy(payload, data[pos:pos+count])
				pos += count
			}
			for _, b := range payload {
				if b >= 0x80 {
					return Track{}, errors.New("invalid channel event data byte")
				}
			}
			track.Events = append(track.Events, Event{Tick: tick, Status: status, Data: payload, Order: order})
			order++

		case status == 0xff:
			running = 0
			if pos >= len(data) {
				return Track{}, io.ErrUnexpectedEOF
			}
			metaType := data[pos]
			pos++
			length, next, err := readVLQ(data, pos)
			if err != nil {
				return Track{}, err
			}
			pos = next
			if uint64(length) > uint64(len(data)-pos) {
				return Track{}, io.ErrUnexpectedEOF
			}
			body := append([]byte(nil), data[pos:pos+int(length)]...)
			pos += int(length)
			if metaType == 0x2f {
				if len(body) != 0 {
					return Track{}, errors.New("invalid end-of-track event")
				}
				track.EndTick = tick
				track.HadEndOfTrack = true
				return track, nil
			}
			track.Events = append(track.Events, Event{Tick: tick, Status: 0xff, MetaType: metaType, Data: body, Order: order})
			order++

		case status == 0xf0 || status == 0xf7:
			running = 0
			length, next, err := readVLQ(data, pos)
			if err != nil {
				return Track{}, err
			}
			pos = next
			if uint64(length) > uint64(len(data)-pos) {
				return Track{}, io.ErrUnexpectedEOF
			}
			body := append([]byte(nil), data[pos:pos+int(length)]...)
			pos += int(length)
			track.Events = append(track.Events, Event{Tick: tick, Status: status, Data: body, Order: order})
			order++

		default:
			return Track{}, fmt.Errorf("unsupported system status 0x%02x", status)
		}
	}
	track.EndTick = tick
	return track, nil
}

func readVLQ(data []byte, pos int) (uint64, int, error) {
	var value uint64
	for i := 0; i < 4; i++ {
		if pos >= len(data) {
			return 0, pos, io.ErrUnexpectedEOF
		}
		b := data[pos]
		pos++
		value = (value << 7) | uint64(b&0x7f)
		if b&0x80 == 0 {
			return value, pos, nil
		}
	}
	return 0, pos, errors.New("variable-length quantity exceeds four bytes")
}

func writeMIDI(m *MIDI) ([]byte, error) {
	if m == nil || m.Division == 0 || m.Division&0x8000 != 0 {
		return nil, errors.New("invalid MIDI structure")
	}
	if m.Format > 2 || len(m.Tracks) == 0 || len(m.Tracks) > math.MaxUint16 {
		return nil, errors.New("invalid MIDI format or track count")
	}
	if m.Format == 0 && len(m.Tracks) != 1 {
		return nil, errors.New("MIDI format 0 must contain exactly one track")
	}

	var out bytes.Buffer
	out.WriteString("MThd")
	_ = binary.Write(&out, binary.BigEndian, uint32(6))
	_ = binary.Write(&out, binary.BigEndian, m.Format)
	_ = binary.Write(&out, binary.BigEndian, uint16(len(m.Tracks)))
	_ = binary.Write(&out, binary.BigEndian, m.Division)
	for i, track := range m.Tracks {
		data, err := encodeTrack(track)
		if err != nil {
			return nil, fmt.Errorf("track %d: %w", i+1, err)
		}
		if uint64(len(data)) > maxTrackBytes {
			return nil, fmt.Errorf("track %d exceeds the MIDI track size limit", i+1)
		}
		out.WriteString("MTrk")
		_ = binary.Write(&out, binary.BigEndian, uint32(len(data)))
		out.Write(data)
	}
	return out.Bytes(), nil
}

func encodeTrack(track Track) ([]byte, error) {
	events := append([]Event(nil), track.Events...)
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].Tick != events[j].Tick {
			return events[i].Tick < events[j].Tick
		}
		return events[i].Order < events[j].Order
	})
	var out bytes.Buffer
	var current uint64
	for _, event := range events {
		if event.Tick < current {
			return nil, errors.New("events are not in chronological order")
		}
		if err := writeDelta(&out, event.Tick-current); err != nil {
			return nil, err
		}
		if err := writeEvent(&out, event); err != nil {
			return nil, err
		}
		current = event.Tick
	}
	endTick := track.EndTick
	if endTick < current {
		endTick = current
	}
	if err := writeDelta(&out, endTick-current); err != nil {
		return nil, err
	}
	out.Write([]byte{0xff, 0x2f, 0x00})
	return out.Bytes(), nil
}

func writeEvent(out *bytes.Buffer, event Event) error {
	switch {
	case event.Status >= 0x80 && event.Status <= 0xef:
		expected := 2
		if event.Status&0xf0 == 0xc0 || event.Status&0xf0 == 0xd0 {
			expected = 1
		}
		if len(event.Data) != expected {
			return fmt.Errorf("invalid channel event 0x%02x length", event.Status)
		}
		for _, b := range event.Data {
			if b >= 0x80 {
				return errors.New("invalid channel event data byte")
			}
		}
		out.WriteByte(event.Status)
		out.Write(event.Data)
	case event.Status == 0xff:
		if event.MetaType == 0x2f {
			return errors.New("end-of-track events are generated automatically")
		}
		out.WriteByte(0xff)
		out.WriteByte(event.MetaType)
		if err := writeVLQ(out, uint64(len(event.Data))); err != nil {
			return err
		}
		out.Write(event.Data)
	case event.Status == 0xf0 || event.Status == 0xf7:
		out.WriteByte(event.Status)
		if err := writeVLQ(out, uint64(len(event.Data))); err != nil {
			return err
		}
		out.Write(event.Data)
	default:
		return fmt.Errorf("unsupported event status 0x%02x", event.Status)
	}
	return nil
}

func writeDelta(out *bytes.Buffer, delta uint64) error {
	for delta > maxVLQ {
		if err := writeVLQ(out, maxVLQ); err != nil {
			return err
		}
		out.Write([]byte{0xff, 0x7f, 0x00})
		delta -= maxVLQ
	}
	return writeVLQ(out, delta)
}

func writeVLQ(out *bytes.Buffer, value uint64) error {
	if value > maxVLQ {
		return errors.New("value exceeds MIDI variable-length quantity limit")
	}
	var buffer [4]byte
	i := len(buffer) - 1
	buffer[i] = byte(value & 0x7f)
	for value >>= 7; value > 0; value >>= 7 {
		i--
		buffer[i] = byte(value&0x7f) | 0x80
	}
	out.Write(buffer[i:])
	return nil
}

func editMIDI(m *MIDI, options MIDIEditOptions) error {
	if options.Velocity < -1 || options.Velocity > 127 || options.Volume < -1 || options.Volume > 127 {
		return errors.New("velocity and volume values must be between 0 and 127")
	}
	if options.Volume == -1 && options.Velocity == -1 &&
		len(options.VelocityByChannel) == 0 && len(options.VolumeByChannel) == 0 {
		return errors.New("no MIDI edit was requested")
	}
	usedChannels := make(map[int]bool)
	volumeAtZero := make(map[int]bool)
	for ti := range m.Tracks {
		for ei := range m.Tracks[ti].Events {
			event := &m.Tracks[ti].Events[ei]
			if event.Status < 0x80 || event.Status > 0xef {
				continue
			}
			channel := int(event.Status & 0x0f)
			usedChannels[channel] = true
			if event.Status&0xf0 == 0x90 && len(event.Data) == 2 && event.Data[1] > 0 {
				if value, selected := channelEditValue(options.Velocity, options.VelocityChannels, options.VelocityByChannel, channel); selected {
					event.Data[1] = value
				}
			}
			if event.Status&0xf0 == 0xb0 && len(event.Data) == 2 && event.Data[0] == 7 {
				if value, selected := channelEditValue(options.Volume, options.VolumeChannels, options.VolumeByChannel, channel); selected {
					event.Data[1] = value
					if event.Tick == 0 {
						volumeAtZero[channel] = true
					}
				}
			}
		}
	}
	if len(m.Tracks) == 0 {
		return errors.New("MIDI contains no tracks")
	}
	for channel := 0; channel < 16; channel++ {
		if !usedChannels[channel] && (options.VelocityChannels[channel] || options.VolumeChannels[channel]) {
			return fmt.Errorf("MIDI channel %d is not present in the file", channel+1)
		}
		if !usedChannels[channel] {
			if _, ok := options.VelocityByChannel[channel]; ok {
				return fmt.Errorf("MIDI channel %d is not present in the file", channel+1)
			}
			if _, ok := options.VolumeByChannel[channel]; ok {
				return fmt.Errorf("MIDI channel %d is not present in the file", channel+1)
			}
		}
		if !usedChannels[channel] || volumeAtZero[channel] {
			continue
		}
		if value, selected := channelEditValue(options.Volume, options.VolumeChannels, options.VolumeByChannel, channel); selected {
			m.Tracks[0].Events = append(m.Tracks[0].Events, Event{
				Tick:   0,
				Status: byte(0xb0 | channel),
				Data:   []byte{7, value},
				Order:  -100 + channel,
			})
		}
	}
	return nil
}

func channelEditValue(value int, selectedChannels map[int]bool, channelValues map[int]byte, channel int) (byte, bool) {
	if channelValue, ok := channelValues[channel]; ok {
		if selectedChannels == nil || selectedChannels[channel] {
			return channelValue, true
		}
		return 0, false
	}
	if value < 0 || (selectedChannels != nil && !selectedChannels[channel]) {
		return 0, false
	}
	return byte(value), true
}

func renameMIDITracks(m *MIDI, assignments []trackNameAssignment) error {
	for _, assignment := range assignments {
		if assignment.Track < 1 || assignment.Track > len(m.Tracks) {
			return fmt.Errorf("track %d is outside the file's track range (1-%d)", assignment.Track, len(m.Tracks))
		}
		track := &m.Tracks[assignment.Track-1]
		events := make([]Event, 0, len(track.Events)+1)
		for _, event := range track.Events {
			if event.Status == 0xff && event.MetaType == 0x03 {
				continue
			}
			events = append(events, event)
		}
		events = append(events, Event{
			Tick:     0,
			Status:   0xff,
			MetaType: 0x03,
			Data:     []byte(assignment.Name),
			Order:    -100000,
		})
		track.Events = events
	}
	return nil
}

type tempoPoint struct {
	Tick  uint64
	US    uint64
	Tempo uint32
}

type tempoChange struct {
	Tick  uint64
	Tempo uint32
	Track int
	Order int
}

func buildTempoMap(m *MIDI) ([]tempoPoint, error) {
	changes := make([]tempoChange, 0)
	for ti, track := range m.Tracks {
		for _, event := range track.Events {
			if event.Status == 0xff && event.MetaType == 0x51 {
				if len(event.Data) != 3 {
					return nil, errors.New("invalid tempo event")
				}
				tempo := uint32(event.Data[0])<<16 | uint32(event.Data[1])<<8 | uint32(event.Data[2])
				if tempo == 0 {
					return nil, errors.New("tempo event cannot be zero")
				}
				changes = append(changes, tempoChange{Tick: event.Tick, Tempo: tempo, Track: ti, Order: event.Order})
			}
		}
	}
	sort.SliceStable(changes, func(i, j int) bool {
		if changes[i].Tick != changes[j].Tick {
			return changes[i].Tick < changes[j].Tick
		}
		if changes[i].Track != changes[j].Track {
			return changes[i].Track < changes[j].Track
		}
		return changes[i].Order < changes[j].Order
	})

	points := []tempoPoint{{Tempo: defaultTempo}}
	for _, change := range changes {
		last := points[len(points)-1]
		if change.Tick < last.Tick {
			return nil, errors.New("tempo events are not chronological")
		}
		us, ok := tickSegmentToUS(change.Tick-last.Tick, last.Tempo, m.Division)
		if !ok || last.US > math.MaxUint64-us {
			return nil, errors.New("tempo map time overflow")
		}
		point := tempoPoint{Tick: change.Tick, US: last.US + us, Tempo: change.Tempo}
		if change.Tick == last.Tick {
			points[len(points)-1] = point
		} else {
			points = append(points, point)
		}
	}
	return points, nil
}

func tickToUS(tick uint64, points []tempoPoint, division uint16) (uint64, error) {
	index := sort.Search(len(points), func(i int) bool { return points[i].Tick > tick }) - 1
	if index < 0 {
		return 0, errors.New("tempo map has no initial point")
	}
	point := points[index]
	delta, ok := tickSegmentToUS(tick-point.Tick, point.Tempo, division)
	if !ok || point.US > math.MaxUint64-delta {
		return 0, errors.New("event time overflow")
	}
	return point.US + delta, nil
}

func tickSegmentToUS(ticks uint64, tempo uint32, division uint16) (uint64, bool) {
	if division == 0 {
		return 0, false
	}
	hi, lo := bits.Mul64(ticks, uint64(tempo))
	if hi >= uint64(division) {
		return 0, false
	}
	us, _ := bits.Div64(hi, lo, uint64(division))
	return us, true
}

func usToMedleyTick(us uint64) (uint64, error) {
	if us > (math.MaxUint64-uint64(defaultTempo)/2)/uint64(medleyPPQN) {
		return 0, errors.New("medley duration overflow")
	}
	return (us*uint64(medleyPPQN) + uint64(defaultTempo)/2) / uint64(defaultTempo), nil
}

func joinMedley(songs []*MIDI, gapSeconds float64) (*MIDI, error) {
	if len(songs) < 2 {
		return nil, errors.New("a medley requires at least two MIDI files")
	}
	gapUSFloat := gapSeconds * 1_000_000
	if math.IsNaN(gapUSFloat) || math.IsInf(gapUSFloat, 0) || gapUSFloat > float64(math.MaxUint64) {
		return nil, errors.New("invalid medley gap")
	}
	gapUS := uint64(math.Round(gapUSFloat))
	out := &MIDI{Format: 1, Division: medleyPPQN}
	tempoTrack := Track{Events: []Event{
		{Tick: 0, Status: 0xff, MetaType: 0x03, Data: []byte("MIDI Medley"), Order: 0},
		{Tick: 0, Status: 0xff, MetaType: 0x51, Data: []byte{0x07, 0xa1, 0x20}, Order: 1},
	}}
	out.Tracks = append(out.Tracks, tempoTrack)
	var offsetUS uint64
	var medleyEndUS uint64

	for songIndex, song := range songs {
		if song == nil {
			return nil, fmt.Errorf("song %d is empty", songIndex+1)
		}
		if song.Format == 2 {
			return nil, fmt.Errorf("%s uses MIDI format 2; convert it to format 0 or 1 first", fmt.Sprintf("input %d", songIndex+1))
		}
		if song.Division == 0 || song.Division&0x8000 != 0 || len(song.Tracks) == 0 {
			return nil, fmt.Errorf("input %d has an invalid MIDI structure", songIndex+1)
		}
		tempoMap, err := buildTempoMap(song)
		if err != nil {
			return nil, fmt.Errorf("input %d: %w", songIndex+1, err)
		}
		var songDurationUS uint64
		for _, track := range song.Tracks {
			endUS, err := tickToUS(track.EndTick, tempoMap, song.Division)
			if err != nil {
				return nil, fmt.Errorf("input %d: %w", songIndex+1, err)
			}
			if endUS > songDurationUS {
				songDurationUS = endUS
			}
			for _, event := range track.Events {
				atUS, err := tickToUS(event.Tick, tempoMap, song.Division)
				if err != nil {
					return nil, fmt.Errorf("input %d: %w", songIndex+1, err)
				}
				if atUS > songDurationUS {
					songDurationUS = atUS
				}
			}
		}

		for _, track := range song.Tracks {
			joinedTrack := Track{}
			for _, event := range track.Events {
				if event.Status == 0xff && event.MetaType == 0x51 {
					continue
				}
				atUS, err := tickToUS(event.Tick, tempoMap, song.Division)
				if err != nil {
					return nil, fmt.Errorf("input %d: %w", songIndex+1, err)
				}
				if offsetUS > math.MaxUint64-atUS {
					return nil, errors.New("medley timeline overflow")
				}
				outTick, err := usToMedleyTick(offsetUS + atUS)
				if err != nil {
					return nil, err
				}
				copyEvent := event
				copyEvent.Tick = outTick
				copyEvent.Data = append([]byte(nil), event.Data...)
				joinedTrack.Events = append(joinedTrack.Events, copyEvent)
			}
			endUS, err := tickToUS(track.EndTick, tempoMap, song.Division)
			if err != nil {
				return nil, fmt.Errorf("input %d: %w", songIndex+1, err)
			}
			if offsetUS > math.MaxUint64-endUS {
				return nil, errors.New("medley timeline overflow")
			}
			joinedTrack.EndTick, err = usToMedleyTick(offsetUS + endUS)
			if err != nil {
				return nil, err
			}
			out.Tracks = append(out.Tracks, joinedTrack)
		}

		if offsetUS > math.MaxUint64-songDurationUS {
			return nil, errors.New("medley timeline overflow")
		}
		medleyEndUS = offsetUS + songDurationUS
		offsetUS = medleyEndUS
		if songIndex < len(songs)-1 {
			if offsetUS > math.MaxUint64-gapUS {
				return nil, errors.New("medley timeline overflow")
			}
			offsetUS += gapUS
		}
	}
	endTick, err := usToMedleyTick(medleyEndUS)
	if err != nil {
		return nil, err
	}
	out.Tracks[0].EndTick = endTick
	return out, nil
}
