package main

import "github.com/egoist/mygo"

func closeMenuAccelerator(tabActive bool) string {
	if tabActive {
		return ""
	}
	return "CmdOrCtrl+W"
}

func applyDocumentTabMenu(tabActive bool) {
	menu := mygo.App.Menu()
	if menu == nil {
		return
	}
	var walk func([]*mygo.MenuItem)
	walk = func(items []*mygo.MenuItem) {
		for _, item := range items {
			if item.Role == mygo.RoleClose {
				item.SetAccelerator(closeMenuAccelerator(tabActive))
			}
			if len(item.Submenu) > 0 {
				walk(item.Submenu)
			}
		}
	}
	walk(menu.Items())
}

func currentCloseMenuAccelerator() string {
	menu := mygo.App.Menu()
	if menu == nil {
		return ""
	}
	var found string
	var walk func([]*mygo.MenuItem)
	walk = func(items []*mygo.MenuItem) {
		for _, item := range items {
			if item.Role == mygo.RoleClose {
				found = item.Accelerator
			}
			if len(item.Submenu) > 0 {
				walk(item.Submenu)
			}
		}
	}
	walk(menu.Items())
	return found
}
