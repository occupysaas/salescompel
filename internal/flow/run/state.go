package run

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/records"
)

// Chosen identifies a choice as it was offered on the screen.
type Chosen struct{ ID, Label string }
type Answer struct {
	Value  value.Value
	Chosen []Chosen
}

type State struct {
	GUID, Screen string
	Path         []Visit
	Values       map[string]value.Value
	Answers      map[string]map[string]Answer
	Loops        map[string]int
	// The back stack loses popped visits. Keep the last visit order of
	// distinct screens so WasSelected can still find the latest offer.
	recent []string
}

type Visit struct {
	Screen string
	Loops  map[string]int
}

type savedAnswer struct {
	Value  json.RawMessage
	Chosen []Chosen
}

func (a Answer) MarshalJSON() ([]byte, error) {
	raw, err := a.Value.Encode()
	if err != nil {
		return nil, err
	}
	return json.Marshal(savedAnswer{raw, a.Chosen})
}

func (a *Answer) UnmarshalJSON(raw []byte) error {
	var saved savedAnswer
	if err := json.Unmarshal(raw, &saved); err != nil {
		return err
	}
	v, err := value.Decode(saved.Value)
	if err == nil {
		*a = Answer{v, saved.Chosen}
	}
	return err
}

type stateJSON struct {
	GUID, Screen string
	Path         []Visit
	Values       map[string]json.RawMessage
	Answers      map[string]map[string]Answer
	Loops        map[string]int
	Recent       []string
}

func (s State) MarshalJSON() ([]byte, error) {
	values := make(map[string]json.RawMessage, len(s.Values))
	for name, v := range s.Values {
		raw, err := v.Encode()
		if err != nil {
			return nil, err
		}
		values[name] = raw
	}
	raw, err := json.Marshal(stateJSON{s.GUID, s.Screen, s.Path, values, s.Answers, s.Loops, s.recent})
	if len(raw) > maxScreenStateBytes {
		return nil, &records.LimitError{Message: limitMessage}
	}
	return raw, err
}

func (s *State) UnmarshalJSON(raw []byte) error {
	var saved stateJSON
	if err := json.Unmarshal(raw, &saved); err != nil {
		return err
	}
	values := make(map[string]value.Value, len(saved.Values))
	for name, raw := range saved.Values {
		v, err := value.Decode(raw)
		if err != nil {
			return err
		}
		values[name] = v
	}
	*s = State{GUID: saved.GUID, Screen: saved.Screen, Path: saved.Path, Loops: saved.Loops,
		Values: values, Answers: saved.Answers, recent: saved.Recent}
	return nil
}

func (s *State) show(name string) {
	s.Screen = name
	recent := make([]string, 0, len(s.recent)+1)
	for _, prev := range s.recent {
		if prev != name {
			recent = append(recent, prev)
		}
	}
	s.recent = append(recent, name)
}

func (s State) wasVisited(screen string) bool {
	if _, ok := s.Answers[screen]; ok {
		return true
	}
	return slices.ContainsFunc(s.Path, func(v Visit) bool { return v.Screen == screen })
}

func (s State) wasSelected(g *flow.Graph, id string) bool {
	offer, _, _ := strings.Cut(id, ".")
	for _, name := range slices.Backward(s.recent) {
		offered := false
		for _, f := range g.Nodes[name].Screen.Fields {
			if !slices.Contains(f.Choices, offer) {
				continue
			}
			offered = true
			for _, c := range s.Answers[name][f.Name].Chosen {
				if c.ID == id {
					return true
				}
			}
		}
		if offered {
			return false
		}
	}
	return false
}

// Record a complete submission; an absent (e.g. hidden) input clears the
// old answer. Display-only fields have no interview resource.
func (s *State) answer(g *flow.Graph, answers map[string]Answer) {
	s.Answers = maps.Clone(s.Answers)
	if s.Answers == nil {
		s.Answers = make(map[string]map[string]Answer)
	}
	current := make(map[string]Answer)
	for _, f := range g.Nodes[s.Screen].Screen.Fields {
		res := g.Resources[f.Name]
		if res == nil || res.Kind != flow.ScreenInput {
			continue
		}
		a, ok := answers[f.Name]
		if !ok {
			a = Answer{Value: value.Null(res.Type)}
		}
		s.Values[res.Name] = a.Value
		current[res.Name] = a
	}
	s.Answers[s.Screen] = current
}
