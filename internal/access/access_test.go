package access

import (
	"math/rand"
	"testing"

	"go.xchunk.org/vela/api"
)

func TestLevels(t *testing.T) {
	b := Set{"homes/", "homes/b/", []Grant{{"projects/", Read}, {"projects/api/", Write}, {"homes/a/Photos/", Read}}}
	c := Set{"homes/", "homes/c/", []Grant{{"", Write}, {"legal/", Read}, {"homes/a/Photos/", Write}}}
	d := Set{"homes/", "homes/d/", nil}
	for _, v := range []struct {
		s    Set
		path string
		want Level
	}{
		{b, "homes/b/", Owner}, {b, "homes/b/x/y.txt", Owner}, {b, "homes/bb/x.txt", None}, {b, "homes/", None}, {b, "homes/a/", None}, {b, "homes/a/Photos/", Read}, {b, "homes/a/Photos/1.jpg", Read}, {b, "homes/a/Photos2/1.jpg", None}, {b, "homes/a/Photos", None}, {b, "projects/", Read}, {b, "projects/x.txt", Read}, {b, "projects/api/", Write}, {b, "projects/api/v1/x", Write}, {b, "projects/apix", Read}, {b, "projectsx/a", None}, {b, "", None},
		{c, "", Write}, {c, "x.txt", Write}, {c, "legal/x.txt", Read}, {c, "homes/", None}, {c, "homes/a/x.txt", None}, {c, "homes/a/Photos/x.jpg", Write}, {c, "homes/c/x.txt", Owner}, {c, "homesick/x.txt", Write}, {d, "homes/d/", Owner}, {d, "x.txt", None},
	} {
		if got := v.s.Level(v.path); got != v.want {
			t.Errorf("%q: got %d want %d", v.path, got, v.want)
		}
	}
}

func TestLocate(t *testing.T) {
	s := Set{"homes/", "homes/b/", []Grant{{"", Write}, {"projects/api/", Read}, {"projects/", Write}, {"homes/a/photos/", Read}}}
	for _, v := range []struct {
		path string
		want Location
	}{
		{"homes/b/x", Location{"home", "homes/b/", "My files"}},
		{"projects/api/x", Location{"shared", "projects/", "projects"}},
		{"homes/a/photos/x", Location{"shared", "homes/a/photos/", "photos"}},
		{"x", Location{"all", "", "All files"}},
		{"homes/a/x", Location{}},
	} {
		got, ok := s.Locate(v.path)
		if got != v.want || ok != (v.want != Location{}) {
			t.Errorf("%q: %v %v", v.path, got, ok)
		}
	}
}

func TestRandomLevels(t *testing.T) {
	r := rand.New(rand.NewSource(42))
	prefixes := []string{"", "homes/a/", "homes/b/", "homes/a/p/", "homes/b/p/", "work/", "work/p/"}
	for range 10000 {
		s := Set{"homes/", "homes/b/", nil}
		for _, p := range prefixes {
			if r.Intn(2) == 0 {
				s.Grants = append(s.Grants, Grant{p, Level(1 + r.Intn(2))})
			}
		}
		path := prefixes[r.Intn(len(prefixes))]
		if r.Intn(2) == 0 {
			path += "file"
		}
		if r.Intn(10) == 0 {
			path = "homes/"
		}
		want := None
		longest := -1
		for _, g := range s.Grants {
			if !api.IsWithin(path, g.Prefix) {
				continue
			}
			sameSpace := (api.IsWithin(path, "homes/a/") && api.IsWithin(g.Prefix, "homes/a/") || api.IsWithin(path, "homes/b/") && api.IsWithin(g.Prefix, "homes/b/"))
			if api.IsWithin(path, "homes/") && !sameSpace {
				continue
			}
			if len(g.Prefix) > longest {
				longest = len(g.Prefix)
				want = g.Level
			}
		}
		if api.IsWithin(path, s.Home) {
			want = Owner
		}
		if got := s.Level(path); got != want {
			t.Fatalf("%v %q: got %d want %d", s, path, got, want)
		}
		if api.IsWithin(path, "homes/") {
			s.Grants = append(s.Grants, Grant{"", Write})
			if s.Level(path) != want {
				t.Fatal("root grant crossed homes boundary")
			}
		}
	}
}
