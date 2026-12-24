package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func renderMedia() string {
	var w strings.Builder
	w.WriteString(`package com.muses.player.core.media.playback

import androidx.media3.session.*
import com.muses.player.core.media.R
import com.muses.player.core.scrape.MediaButton
import com.muses.player.core.scrape.MediaToggle
import kotlinx.coroutines.launch
import kotlinx.coroutines.sync.withLock

@androidx.media3.common.util.UnstableApi
internal object NotificationBindings {
    val actions = mapOf(
`)
	for _, c := range contract.NotificationCommands {
		fmt.Fprintf(&w, "        %q to SessionCommand(%q, android.os.Bundle.EMPTY),\n", c.Key, c.Action)
	}
	w.WriteString(`    )
    fun command(action: String) = actions.entries.firstOrNull { it.value.customAction == action }?.key
    fun order(button: CommandButton) = when (button.sessionCommand?.customAction) {
`)
	for _, c := range contract.NotificationCommands {
		fmt.Fprintf(&w, "        %q -> %d\n", c.Action, c.Order)
	}
	w.WriteString(`        else -> 0
    }
    fun button(item: MediaButton): CommandButton {
        val icon = when (item.command) {
`)
	for _, c := range contract.NotificationCommands {
		fmt.Fprintf(&w, "            %q -> if (item.selected) R.drawable.ic_notification_%s else R.drawable.ic_notification_%s\n", c.Key, c.On, c.Off)
	}
	w.WriteString(`            else -> error("通知按钮未注册")
        }
        return CommandButton.Builder(CommandButton.ICON_UNDEFINED)
            .setCustomIconResId(icon).setDisplayName(item.label).setEnabled(item.enabled)
            .setSessionCommand(actions.getValue(item.command))
            .setSlots(CommandButton.SLOT_OVERFLOW).build()
    }
}

internal object SessionFields {
`)
	path, args, pairs := []string{}, []string{}, []string{}
	for _, n := range contract.LegacySessionPath {
		path = append(path, fmt.Sprintf("%q", n))
	}
	for _, f := range contract.SessionFields {
		args = append(args, f.Name+": String?")
		pairs = append(pairs, fmt.Sprintf("%q to %s", f.Key, f.Name))
	}
	fmt.Fprintf(&w, "    val path = listOf(%s)\n    fun values(%s) = arrayOf(\n        %s\n    )\n}\n", strings.Join(path, ", "), strings.Join(args, ", "), strings.Join(pairs, ",\n        "))
	w.WriteString("\ninternal class MediaEvents(events: androidx.media3.common.Player.Events, changed: Boolean) {\n")
	for _, rule := range contract.PlaybackEvents {
		terms := []string{}
		for _, name := range rule.Events {
			if name == "reset" {
				terms = append(terms, "reset")
				continue
			}
			terms = append(terms, "events.contains(androidx.media3.common.Player.EVENT_"+name+")")
		}
		if rule.Effect == "reset" {
			terms[0] = "changed && " + terms[0]
		}
		fmt.Fprintf(&w, "    val %s = %s\n", rule.Effect, strings.Join(terms, " || "))
	}
	w.WriteString("}\n")
	return w.String() + mediaCallback()
}
