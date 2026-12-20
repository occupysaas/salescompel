package run

import (
	"context"
	"maps"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/flow/richtext"
	"salescompel/internal/records"
)

// SaveAnswers stores a screen's answers without checking them and stays on
// that screen, as Pause does.
func SaveAnswers(g *flow.Graph, s State, answers map[string]Answer) State {
	s.Values = maps.Clone(s.Values)
	s.answer(g, answers)
	return s
}

// PausedText renders the current screen's paused text as display text.
func PausedText(ctx context.Context, tx *records.Tx, g *flow.Graph, s State, now time.Time) ([]richtext.Node, error) {
	d, err := openScreen(ctx, tx, g, s, now)
	if err != nil {
		return nil, err
	}
	nodes := d.content(d.screen.PausedParts, true)
	if err := d.evaluationError(); err != nil {
		return nil, err
	}
	return nodes, nil
}
