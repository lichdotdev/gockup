// Command gockup draws mockups with Gio's widget/material and with every
// design system added to it (add_design_system, over MCP).
package main

import (
	"github.com/lichdotdev/gockup"
	"github.com/lichdotdev/gockup/material"
	_ "github.com/lichdotdev/gockup/winicon"
)

func main() { gockup.Main(material.System()) }
