package sources

import (
	"cmp"
	"strings"
	"testing"
	"time"
)

// Each demo item opens its own details, not those of another one.
func TestDemoDetailsMatchTheirItem(t *testing.T) {
	seen := map[string]string{} // text → title
	for _, in := range DemoInstances() {
		items, err := in.Src.Fetch(t.Context(), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range items {
			d, err := in.Src.(Detailer).Details(t.Context(), cmp.Or(it.Ref, it.ID))
			if err != nil {
				t.Errorf("%s: %v", it.Title, err)
				continue
			}
			text := d.Body
			for _, c := range d.Comments {
				text += "\n" + c.Text
			}
			if strings.TrimSpace(text) == "" {
				t.Errorf("%s: no text", it.Title)
			}
			if other, ok := seen[text]; ok {
				t.Errorf("%s: same text as %s", it.Title, other)
			}
			seen[text] = it.Title
			if in.Name == "mail" {
				if len(d.Fields) == 0 || !strings.Contains(it.Detail, "\nSubject: "+d.Fields[0][1]+"\n") {
					t.Errorf("%s: subject %v isn't the item's", it.Title, d.Fields)
				}
			}
		}
	}
	if _, err := (Demo{"issues"}).Details(t.Context(), "nope"); err == nil {
		t.Error("an unknown id gave details")
	}
}
