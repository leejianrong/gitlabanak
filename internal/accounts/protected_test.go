package accounts

import "testing"

func TestGlob(t *testing.T) {
	for _, c := range []struct {
		pattern, name string
		want          bool
	}{
		{"main", "main", true}, {"main", "main2", false}, {"release/*", "release/1.0", true},
		{"release/*", "release", false}, {"*-stable", "1-2-stable", true}, {"*-stable", "stable-x", false},
		{"a*b*c", "aXbYc", true}, {"a*b*c", "acb", false}, {"*", "anything/at/all", true},
	} {
		if got := glob(c.pattern, c.name); got != c.want {
			t.Errorf("glob(%q, %q) = %v", c.pattern, c.name, got)
		}
	}
}

func TestAccessUnionsOverlappingRules(t *testing.T) {
	rules := []Protection{{Name: "main", Push: Maintainer, Merge: Developer}, {Name: "*", Push: 0, Merge: 0}}
	if a := Access(rules, "topic", Developer); !a.Protected || a.MayPush {
		t.Errorf("a rule that allows no one still protects: %+v", a)
	}
	if a := Access(rules, "main", Developer); a.MayPush || !a.MayMerge {
		t.Errorf("developer on main: %+v", a)
	}
	if a := Access(rules, "main", Maintainer); !a.MayPush || a.MayForcePush {
		t.Errorf("maintainer on main: %+v", a)
	}
	if a := Access(nil, "main", Developer); a.Protected || !a.MayPush || !a.MayForcePush {
		t.Errorf("no rules: %+v", a)
	}
	if a := Access([]Protection{{Name: "main", Push: Maintainer, AllowForcePush: true}}, "main", Owner); !a.MayForcePush {
		t.Errorf("force allowed: %+v", a)
	}
}

func TestProtectionsRoundTrip(t *testing.T) {
	s, ctx := newStore(t), t.Context()
	if err := s.SetProtection(ctx, 5, Protection{Name: "main", Push: Maintainer, Merge: Developer}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProtection(ctx, 5, Protection{Name: "main", Push: 0, Merge: Maintainer, AllowForcePush: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.SetProtection(ctx, 5, Protection{Name: "x", Push: 35}); err == nil {
		t.Error("an odd level was accepted")
	}
	got, _ := s.Protections(ctx, 5)
	if len(got) != 1 || got[0].Push != 0 || got[0].Merge != Maintainer || !got[0].AllowForcePush {
		t.Errorf("replace: %+v", got)
	}
	if other, _ := s.Protections(ctx, 6); len(other) != 0 {
		t.Errorf("another project sees it: %+v", other)
	}
	if ok, _ := s.DeleteProtection(ctx, 5, "main"); !ok {
		t.Error("delete")
	}
	if ok, _ := s.DeleteProtection(ctx, 5, "main"); ok {
		t.Error("delete twice")
	}
}
