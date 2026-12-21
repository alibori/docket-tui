package sources

import (
	"reflect"
	"testing"
)

func TestGitHubType(t *testing.T) {
	if _, err := githubType.New(Settings{"orgs": []any{"acme", "Col-legi-de-Fisios"}}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "acme corp", "acme OR x", "-acme", "a/b"} {
		if _, err := githubType.New(Settings{"orgs": []string{bad}}); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, err := githubType.New(Settings{"api_url": "http://ghe"}); err == nil {
		t.Error("http API URL accepted")
	}
}

func TestBitbucketType(t *testing.T) {
	if typ, ok := TypeNamed("bitbucket"); !ok || typ.Label != "Bitbucket" {
		t.Fatal("not registered")
	}
	src, err := bitbucketType.New(Settings{"email": "me@acme.com", "api_token": "x", "workspace": "acme", "repos": []any{"web", "acme/my.api"}})
	if b, _ := src.(Bitbucket); err != nil || !reflect.DeepEqual(b.Repos, []string{"web", "my.api"}) || b.Token != "x" {
		t.Errorf("%+v, %v", src, err)
	}
	for _, bad := range []Settings{{"workspace": ""}, {"workspace": "https://bitbucket.org/acme"}, {"workspace": ".."},
		{"workspace": "acme", "repos": []string{".."}}, {"workspace": "acme", "repos": []string{"other/web"}}, {"workspace": "acme", "repos": []string{"a b"}}} {
		if _, err := bitbucketType.New(bad); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestFieldParseFormat(t *testing.T) {
	list := Field{Key: "l", Kind: List}
	if v, _ := list.Parse(" a, ,b "); !reflect.DeepEqual(v, []string{"a", "b"}) {
		t.Errorf("list = %v", v)
	}
	num := Field{Key: "n", Label: "Every", Kind: Number, Default: "30"}
	if v, _ := num.Parse(""); v != 30 {
		t.Errorf("empty number = %v", v)
	}
	for _, bad := range []string{"-1", "1.5", "soon"} {
		if _, err := num.Parse(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	yes := Field{Key: "b", Label: "Only", Kind: Bool, Default: "no"}
	for typed, want := range map[string]bool{"": false, "no": false, "Yes": true, "true": true} {
		v, err := yes.Parse(typed)
		if v != want || err != nil || yes.Format(Settings{"b": v}) != map[bool]string{true: "yes", false: "no"}[want] {
			t.Errorf("bool %q = %v, %v", typed, v, err)
		}
	}
	if _, err := yes.Parse("maybe"); err == nil {
		t.Error("bool: maybe accepted")
	}
	if got := list.Format(Settings{"l": []any{"x", "y"}}); got != "x, y" {
		t.Errorf("format = %q", got)
	}
}

// Issues and pull requests refresh by themselves unless that is turned off.
func TestDefaultInterval(t *testing.T) {
	for _, typ := range []Type{jiraType, githubType, bitbucketType} {
		if n := typ.WithDefaults(Settings{}).Int("interval_minutes"); n != 5 {
			t.Errorf("%s: every %d minutes, want 5", typ.Name, n)
		}
		if n := typ.WithDefaults(Settings{"interval_minutes": 0}).Int("interval_minutes"); n != 0 {
			t.Errorf("%s: 0 became %d", typ.Name, n)
		}
	}
}
