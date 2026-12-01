// Command gockup-material is gockup wired to Gio's widget/material.
// Copy it into your design system's repo and register your own components.
package main

import (
	giomaterial "gioui.org/widget/material"

	"github.com/lichdotdev/gockup"
	"github.com/lichdotdev/gockup/material"
)

func main() {
	r := gockup.NewRegistry()
	material.Register(r, giomaterial.NewTheme())
	gockup.Main(r)
}
