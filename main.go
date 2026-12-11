package main

import (
	"context"
	"embed"
	"io/fs"
	"log"

	"github.com/egoist/mygo"
)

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

func main() {
	frontend, err := fs.Sub(embeddedFrontend, "web")
	if err != nil {
		log.Fatal(err)
	}
	mygo.SetFrontend(frontend)
	mygo.Bind(&Desktop{})
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:  "Godot 引擎模板构建器",
			Width:  1260,
			Height: 820,
			URL:    "/",
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
