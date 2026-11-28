package main

import (
	_ "embed"

	"github.com/egoist/mygo"
)

//go:embed assets/tray.png
var trayIcon []byte

func installTray(window *mygo.Window, remote *Remote) {
	var tray *mygo.Tray
	remove := func() {
		if tray != nil {
			tray.Destroy()
			tray = nil
		}
	}
	show := func() {
		if window.IsDestroyed() {
			return
		}
		window.Show()
		window.Restore()
		window.Focus()
		remove()
	}
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示窗口", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
		{ID: "global", Label: "全局快捷键", Type: mygo.MenuItemCheckbox,
			Click: func(*mygo.MenuItem, *mygo.Window) {
				// Registering a hotkey dispatches back to the UI thread.
				go func() {
					if err := remote.toggleGlobal(); err != nil {
						remote.setTrayNotice(err.Error())
						mygo.RunOnMain(show)
					}
				}()
			}},
		mygo.Separator(),
		{Label: "退出", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
	window.OnMinimize(func() {
		// Leave WM_SIZE before hiding the window. All tray and window work
		// stays on MyGo's UI thread.
		go mygo.RunOnMain(func() {
			if window.IsDestroyed() || !window.IsMinimized() || tray != nil || !remote.State().Settings.MinimizeToTray {
				return
			}
			icon, err := mygo.NewTray(mygo.TrayOptions{
				ID: "phone-page-remote", Icon: trayIcon, ToolTip: "手机翻页器", Menu: menu,
			})
			if err != nil {
				remote.setTrayNotice("系统托盘暂不可用，已最小化到任务栏。")
				return
			}
			tray = icon
			// Keep the normal taskbar entry when the shell cannot locate the icon.
			if tray.Bounds().Width == 0 {
				remove()
				remote.setTrayNotice("系统托盘暂不可用，已最小化到任务栏。")
				return
			}
			icon.OnClick(show)
			icon.OnRightClick(func() {
				state := remote.State()
				item := menu.ItemByID("global")
				item.SetChecked(state.Global)
				item.SetEnabled(state.Global || state.Device != "")
				icon.SetMenu(menu)
			})
			remote.setTrayNotice("")
			window.Hide()
		})
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { remove() })
}

func (r *Remote) setTrayNotice(message string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.state.TrayNotice = message
}
