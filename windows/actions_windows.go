package main

import (
	"errors"
	"slices"

	gesture "phonepage/windows/gesture/zz_gesture"
)

const (
	customMode        = "custom"
	defaultActionA    = "swipe_right"
	defaultActionB    = "swipe_left"
	lastLegacyCommand = 8
)

// Indexes are the on-wire opcodes shared with Android's PageProtocol.
var commandActions = [...]string{
	"", "swipe_left", "swipe_right", "swipe_up", "swipe_down",
	"scroll_down", "scroll_up", "back", "home", "volume_up", "volume_down", "media_toggle",
}

func actionCommand(action string) byte {
	index := slices.Index(commandActions[1:], action)
	return byte(index + 1)
}

func validMode(mode string) bool {
	return mode == customMode || gesture.Command(mode, "next") != 0
}

func (p preferences) command(slot string) byte {
	if p.Mode != customMode {
		return byte(gesture.Command(p.Mode, slot))
	}
	switch slot {
	case "prev":
		return actionCommand(p.ActionA)
	case "next":
		return actionCommand(p.ActionB)
	default:
		return 0
	}
}

func (r *Remote) SetAction(slot, action string) error {
	if actionCommand(action) == 0 {
		return errors.New("未知手机操作")
	}
	r.keysMu.Lock()
	defer r.keysMu.Unlock()
	next := r.State().Settings
	switch slot {
	case "prev":
		next.ActionA = action
	case "next":
		next.ActionB = action
	default:
		return errors.New("未知操作键")
	}
	return r.save(next)
}
