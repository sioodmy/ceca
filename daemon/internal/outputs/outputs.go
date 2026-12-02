package outputs

import (
	"context"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

type DeviceType string

const (
	TypeBluetoothHeadphones DeviceType = "bluetooth_headphones"
	TypeBluetoothSpeaker    DeviceType = "bluetooth_speaker"
	TypeWiredHeadphones     DeviceType = "wired_headphones"
	TypeUSBAudio            DeviceType = "usb_audio"
	TypeSpeakers            DeviceType = "speakers"
	TypeOther               DeviceType = "other"
)

type Device struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Type        DeviceType `json:"type"`
	Codec       string     `json:"codec,omitempty"`
	IsActive    bool       `json:"is_active"`
	IsBluetooth bool       `json:"is_bluetooth"`
	IsExternal  bool       `json:"is_external"`
}

type State struct {
	ActiveDevice     Device   `json:"active_device"`
	AvailableDevices []Device `json:"available_devices"`
}

type Monitor struct {
	mu          sync.RWMutex
	state       State
	subscribers map[chan State]struct{}
	stopCh      chan struct{}
}

var sinkLineRegex = regexp.MustCompile(`^[\s│├└─]*(\*)?\s*(\d+)\.\s+(.+?)(?:\s+\[vol:[^\]]+\])?\s*$`)

func NewMonitor() *Monitor {
	m := &Monitor{
		state: State{
			ActiveDevice: Device{
				ID:       "default",
				Name:     "Audio",
				Type:     TypeSpeakers,
				IsActive: true,
			},
			AvailableDevices: []Device{},
		},
		subscribers: make(map[chan State]struct{}),
		stopCh:      make(chan struct{}),
	}
	m.Refresh()
	go m.pollLoop()
	return m
}

func (m *Monitor) Close() {
	select {
	case <-m.stopCh:
	default:
		close(m.stopCh)
	}
}

func (m *Monitor) Subscribe() chan State {
	ch := make(chan State, 4)
	m.mu.Lock()
	m.subscribers[ch] = struct{}{}
	cur := m.state
	m.mu.Unlock()
	ch <- cur
	return ch
}

func (m *Monitor) Unsubscribe(ch chan State) {
	m.mu.Lock()
	delete(m.subscribers, ch)
	m.mu.Unlock()
	close(ch)
}

func (m *Monitor) State() State {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state
}

func (m *Monitor) SetDefault(id string) error {
	if id == "" || id == "default" {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := exec.CommandContext(ctx, "wpctl", "set-default", id).Run(); err != nil {
		return err
	}
	m.Refresh()
	return nil
}

func (m *Monitor) Refresh() State {
	next := queryPipeWireSinks()
	m.mu.Lock()
	changed := !statesEqual(m.state, next)
	m.state = next
	if changed {
		for ch := range m.subscribers {
			select {
			case ch <- next:
			default:
			}
		}
	}
	m.mu.Unlock()
	return next
}

func (m *Monitor) pollLoop() {
	ticker := time.NewTicker(4 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.stopCh:
			return
		case <-ticker.C:
			m.Refresh()
		}
	}
}

func queryPipeWireSinks() State {
	fallback := State{
		ActiveDevice: Device{
			ID:       "default",
			Name:     "Głośniki",
			Type:     TypeSpeakers,
			IsActive: true,
		},
		AvailableDevices: []Device{},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "wpctl", "status").Output()
	if err != nil {
		return fallback
	}

	lines := strings.Split(string(out), "\n")
	inAudio := false
	inSinks := false

	devices := make([]Device, 0, 4)
	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "Audio" {
			inAudio = true
			inSinks = false
			continue
		}
		if inAudio && (trimmed == "Video" || trimmed == "Settings") {
			break
		}
		if !inAudio {
			continue
		}
		if strings.Contains(trimmed, "Sinks:") {
			inSinks = true
			continue
		}
		if inSinks {
			if strings.Contains(trimmed, "Sources:") || strings.Contains(trimmed, "Filters:") || strings.Contains(trimmed, "Streams:") || strings.Contains(trimmed, "Devices:") {
				inSinks = false
				continue
			}
			m := sinkLineRegex.FindStringSubmatch(raw)
			if len(m) == 4 {
				isActive := m[1] == "*"
				id := m[2]
				name := strings.TrimSpace(m[3])
				dev := inspectSink(ctx, id, name, isActive)
				devices = append(devices, dev)
			}
		}
	}

	if len(devices) == 0 {
		return fallback
	}

	active := devices[0]
	for _, d := range devices {
		if d.IsActive {
			active = d
			break
		}
	}

	return State{
		ActiveDevice:     active,
		AvailableDevices: devices,
	}
}

func inspectSink(ctx context.Context, id, fallbackName string, isActive bool) Device {
	dev := Device{
		ID:       id,
		Name:     fallbackName,
		Type:     TypeOther,
		IsActive: isActive,
	}

	out, err := exec.CommandContext(ctx, "wpctl", "inspect", id).Output()
	if err != nil {
		classifyByName(&dev)
		return dev
	}

	var api, nodeName, codec, desc, formFactor string
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "*"))
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		v := strings.Trim(strings.TrimSpace(line[idx+1:]), `"`)
		switch k {
		case "device.api":
			api = strings.ToLower(v)
		case "node.name":
			nodeName = strings.ToLower(v)
		case "api.bluez5.codec":
			codec = strings.ToUpper(v)
		case "node.description":
			desc = v
		case "device.form-factor":
			formFactor = strings.ToLower(v)
		}
	}

	if desc != "" {
		dev.Name = desc
	}
	if codec != "" {
		dev.Codec = codec
	}

	lowerName := strings.ToLower(dev.Name)
	if api == "bluez5" || strings.Contains(nodeName, "bluez") {
		dev.IsBluetooth = true
		dev.IsExternal = true
		if formFactor == "speaker" || strings.Contains(lowerName, "speaker") || strings.Contains(lowerName, "jbl") || strings.Contains(lowerName, "boom") {
			dev.Type = TypeBluetoothSpeaker
		} else {
			dev.Type = TypeBluetoothHeadphones
		}
		return dev
	}

	if strings.Contains(nodeName, "usb") || strings.Contains(lowerName, "usb") || strings.Contains(lowerName, "dac") {
		dev.Type = TypeUSBAudio
		dev.IsExternal = true
		return dev
	}

	classifyByName(&dev)
	return dev
}

func classifyByName(dev *Device) {
	lower := strings.ToLower(dev.Name)
	switch {
	case strings.Contains(lower, "headphone") || strings.Contains(lower, "headset") || strings.Contains(lower, "słuchawki"):
		dev.Type = TypeWiredHeadphones
		dev.IsExternal = true
	case strings.Contains(lower, "speaker") || strings.Contains(lower, "stereo") || strings.Contains(lower, "built-in") || strings.Contains(lower, "analog"):
		dev.Type = TypeSpeakers
	default:
		dev.Type = TypeOther
	}
}

func statesEqual(a, b State) bool {
	if a.ActiveDevice != b.ActiveDevice || len(a.AvailableDevices) != len(b.AvailableDevices) {
		return false
	}
	for i := range a.AvailableDevices {
		if a.AvailableDevices[i] != b.AvailableDevices[i] {
			return false
		}
	}
	return true
}
