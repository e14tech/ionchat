package tnc

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// AudioDevice is one capture or playback entry from ionlink --list-audio.
type AudioDevice struct {
	Kind      string
	ID        string
	Name      string
	IsDefault bool
}

// DisplayName is the friendly label shown in the sound-card dropdowns.
func (d AudioDevice) DisplayName() string {
	name := strings.TrimSpace(d.Name)
	if name == "" {
		name = d.ID
	}
	if d.IsDefault {
		return name + " (default)"
	}
	return name
}

// ParseListAudio parses ionlink --list-audio output. Each line is
// kind, ID, and name separated by tabs. Capture entries whose name
// starts with "Monitor of " are hidden. A trailing " default" on the
// name marks the system default device.
func ParseListAudio(output string) []AudioDevice {
	var out []AudioDevice
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) < 3 {
			continue
		}
		kind := strings.ToLower(strings.TrimSpace(parts[0]))
		id := strings.TrimSpace(parts[1])
		name := strings.TrimSpace(parts[2])
		isDefault := false
		if strings.HasSuffix(name, " default") {
			isDefault = true
			name = strings.TrimSpace(strings.TrimSuffix(name, " default"))
		}
		if kind == "capture" && strings.HasPrefix(strings.ToLower(name), "monitor of ") {
			continue
		}
		if kind != "capture" && kind != "playback" {
			continue
		}
		out = append(out, AudioDevice{
			Kind:      kind,
			ID:        id,
			Name:      name,
			IsDefault: isDefault,
		})
	}
	return out
}

// FilterAudio returns devices of one kind (capture or playback).
func FilterAudio(devs []AudioDevice, kind string) []AudioDevice {
	kind = strings.ToLower(kind)
	var out []AudioDevice
	for _, d := range devs {
		if d.Kind == kind {
			out = append(out, d)
		}
	}
	return out
}

// ListAudio runs `ionlink --list-audio` and parses the result.
func ListAudio(ctx context.Context, ionlinkPath string) ([]AudioDevice, error) {
	if strings.TrimSpace(ionlinkPath) == "" {
		ionlinkPath = DefaultIonLinkPath()
	}
	if ctx == nil {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, ionlinkPath, "--list-audio")
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ionlink --list-audio: %w", err)
	}
	return ParseListAudio(string(out)), nil
}
