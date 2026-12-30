// Package access resolves account permissions and navigation locations.
package access

import "go.xchunk.org/vela/api"

// Level orders permissions from weakest to strongest.
type Level int

const (
	// None denies access.
	None Level = iota
	// Read permits reading.
	Read
	// Write permits reading and modification.
	Write
	// Owner identifies the account's own space.
	Owner
)

// Grant applies a read or write level to a directory tree.
type Grant struct {
	Prefix string
	Level  Level
}

// Set holds the account's home and current grants.
type Set struct {
	HomesRoot string
	Home      string
	Grants    []Grant
}

// Location describes the outermost place shown in navigation.
type Location struct {
	Kind   string
	Prefix string
	Label  string
}

func (s Set) candidates(path string) []Grant {
	if !api.IsWithin(path, s.HomesRoot) {
		return s.Grants
	}
	// A grant outside the personal space cannot cross its boundary.
	for i := len(s.HomesRoot); i < len(path); i++ {
		if path[i] == '/' {
			space := path[:i+1]
			var grants []Grant
			for _, g := range s.Grants {
				if api.IsWithin(g.Prefix, space) {
					grants = append(grants, g)
				}
			}
			return grants
		}
	}
	return nil
}

// Level returns the permission from the most specific applicable grant.
func (s Set) Level(path string) Level {
	if api.IsWithin(path, s.Home) {
		return Owner
	}
	best := -1
	level := None
	for _, g := range s.candidates(path) {
		if len(g.Prefix) > best && api.IsWithin(path, g.Prefix) {
			best = len(g.Prefix)
			level = g.Level
		}
	}
	return level
}

// Locate returns the navigation location for an accessible path.
func (s Set) Locate(path string) (Location, bool) {
	if api.IsWithin(path, s.Home) {
		return Location{"home", s.Home, "My files"}, true
	}
	var outer string
	for _, g := range s.candidates(path) {
		if g.Prefix != "" && api.IsWithin(path, g.Prefix) && (outer == "" || len(g.Prefix) < len(outer)) {
			outer = g.Prefix
		}
	}
	if outer != "" {
		return Location{"shared", outer, api.BaseName(outer)}, true
	}
	if s.Level(path) > None {
		return Location{"all", "", "All files"}, true
	}
	return Location{}, false
}
