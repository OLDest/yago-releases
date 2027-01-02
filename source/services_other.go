//go:build !windows && !android && !linux

package main

import (
	"errors"
	"yago/internal/music"
)

func newGuestMusify(string) (*music.Musify, error) {
	return nil, errors.New("Musify недоступен на этой платформе")
}
func (u *UI) openMusifyCharts() {}

// openChartSettings leaves unsupported Musify settings closed on other platforms.
func (u *UI) openChartSettings() {}

// showChartSettings leaves unsupported Musify settings closed on other platforms.
func (u *UI) showChartSettings() {}

// applyMusifyChartSettings does not apply settings for an unavailable provider.
func (u *UI) applyMusifyChartSettings() {}

// selectMusifyChart does not select a chart for an unavailable provider.
func (u *UI) selectMusifyChart(string) {}
