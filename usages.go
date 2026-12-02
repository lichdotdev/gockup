package gockup

import (
	"fmt"
	"strings"

	"github.com/lichdotdev/gockup/dsl"
)

// itemUse is an item calling a component, as written: count calls of it.
type itemUse struct {
	kind  dsl.DeclKind
	name  string
	count int
}

// usages are the screens, then the components, that call the component
// frag in their own text; a component used through another counts for that
// one only.
func usages(decls []dsl.Decl, frag string) []itemUse {
	var calls func(n *dsl.Node) int
	calls = func(n *dsl.Node) int {
		if n == nil {
			return 0
		}
		c := 0
		if n.Type == frag {
			c = 1
		}
		for _, k := range n.Children {
			c += calls(k)
		}
		return c
	}
	var out []itemUse
	for _, kind := range []dsl.DeclKind{dsl.ScreenDecl, dsl.FragmentDecl} {
		for _, d := range decls {
			if d.Kind != kind || kind == dsl.FragmentDecl && d.Name == frag {
				continue
			}
			// one at a time: a broken item leaves the others counted
			f, err := dsl.ParseDecls([]dsl.Decl{d})
			if err != nil {
				continue
			}
			n := 0
			for _, sc := range f.Screens {
				n += calls(sc.Root)
			}
			for _, fr := range f.Fragments {
				n += calls(fr.Root)
			}
			if n > 0 {
				out = append(out, itemUse{kind, d.Name, n})
			}
		}
	}
	return out
}

// usagesSection writes the inspector's list of what uses the selected
// component.
func (a *studio) usagesSection(b *strings.Builder) {
	us := usages(a.decls, a.selName)
	if len(us) == 0 {
		fmt.Fprintf(b, "Text text=\"Used nowhere\" size=13 color=%q\n", mutedColor)
		return
	}
	fmt.Fprintf(b, "Text text=%q size=12 bold=true color=%q\n", fmt.Sprintf("USED IN · %d", len(us)), mutedColor)
	b.WriteString("Flex axis=vertical align=stretch {\n")
	for _, u := range us {
		count := ""
		if u.count > 1 {
			count = fmt.Sprintf("×%d", u.count)
		}
		icon := kindIcon[u.kind]
		fmt.Fprintf(b, "UsageRow icon=%q iconColor=%q name=%q count=%q open=%q\n", icon[0], icon[1], u.name, count, "sel:"+string(u.kind)+":"+u.name)
	}
	b.WriteString("}\n")
}
