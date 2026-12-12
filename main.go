package main

import (
	"context"
	"embed"
	"io/fs"
	"log"

	"github.com/egoist/mygo"
)

//go:generate go run github.com/tc-hib/go-winres@v0.3.3 make --in assets/windows-icon.json --out app_icon --arch amd64
//go:embed web/*
var embeddedFrontend embed.FS

type Desktop struct{}

func (*Desktop) ChooseOutput(ctx context.Context) (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    mygo.CallerWindow(ctx),
		Title:     "选择输出目录",
		Directory: true,
	})
	if err != nil || len(paths) == 0 {
		return "", err
	}
	return paths[0], nil
}

func (*Desktop) OpenOutput(path string) error {
	dir, err := checkedOutputDir(path)
	if err != nil {
		return err
	}
	return mygo.Shell.OpenPath(dir)
}

func watchProfileClose(window *mygo.Window) {
	// The window and quit handlers share this state on the UI thread.
	var pending, approved bool
	confirm := func(proceed func()) {
		if pending {
			return
		}
		pending = true
		go func() {
			allow, err := mygo.EvalAs[bool](window.Page(), `globalThis.confirmProfileLeave?.() ?? true`)
			if err != nil {
				log.Printf("检查未保存配置：%v", err)
			}
			mygo.RunOnMain(func() {
				pending = false
				if err == nil && allow && !window.IsDestroyed() {
					approved = true
					proceed()
				}
			})
		}()
	}
	window.OnClose(func(event *mygo.CloseEvent) {
		if !approved {
			event.PreventDefault()
			confirm(window.Close)
		}
	})
	offQuit := mygo.App.OnBeforeQuit(func(event *mygo.QuitEvent) {
		if event.SessionEnding {
			approved = true
		}
		if !approved {
			event.PreventDefault()
			confirm(mygo.App.Quit)
		}
	})
	window.OnClosed(offQuit)
}

func main() {
	frontend, err := fs.Sub(embeddedFrontend, "web")
	if err != nil {
		log.Fatal(err)
	}
	mygo.SetFrontend(frontend)
	mygo.Bind(&Desktop{})
	mygo.App.WhenReady(func() {
		window := mygo.NewWindow(mygo.WindowOptions{
			Title:  "Godot 引擎模板构建器",
			Width:  1260,
			Height: 820,
			URL:    "/",
		})
		watchProfileClose(window)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
