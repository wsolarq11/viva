package ui_test

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"testing"
)

func TestFieldSearchPurposeWithAddonsAndEditing(t *testing.T) {
	query, plain := "", ""
	search := true
	d := openPage(t, func() {
		ui.Column().Children(func() {
			b := ui.TextField(&query, "Query", "Hosts").Width(240).Icon(testIcon).Action(testIcon, "Clear")
			if search {
				b.Search()
			}
			ui.TextField(&plain, "Plain", "")
		})
	})
	hit := d.hit("Query")
	if !hit.Search || hit.Role != gfx.RoleTextField || !hit.Focusable {
		t.Fatalf("search hit=%+v", hit)
	}
	if d.hit("Plain").Search || d.hit("Clear").Search {
		t.Fatal("search purpose leaked")
	}
	if d.hit("Clear").SkipTab {
		t.Fatal("ordinary Action lost its default Tab stop")
	}
	d.click("Query")
	d.typeText("host")
	if query != "host" {
		t.Fatalf("query=%q", query)
	}
	search = false
	if err := d.driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if d.hit("Query").Search {
		t.Fatal("search declaration persisted after removal")
	}
}

func TestFieldSearchClearDoesNotAddTabStop(t *testing.T) {
	query, next := "needle", ""
	clears := 0
	d := openPage(t, func() {
		ui.Column().Children(func() {
			field := ui.TextField(&query, "Query", "").Search().Action(testIcon, "Clear").ActionTabStop(false)
			if field.ActionClicked() {
				query = ""
				clears++
			}
			ui.TextField(&next, "Next", "")
		})
	})
	clear := d.hit("Clear")
	if !clear.SkipTab || !clear.Focusable || clear.Role != gfx.RoleButton {
		t.Fatalf("clear semantics=%+v", clear)
	}
	d.click("Query")
	if err := d.driver.Key(gfx.KeyTab, 0); err != nil {
		t.Fatal(err)
	}
	if d.driver.Snapshot().Focused != d.hit("Next").ID {
		t.Fatal("clear action added an extra Tab stop")
	}
	d.click("Clear")
	d.typeText("again")
	if clears != 1 || query != "again" {
		t.Fatalf("clear lost field focus: clears=%d query=%q", clears, query)
	}
}
