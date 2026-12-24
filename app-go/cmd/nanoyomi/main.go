package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/tszlznl/nanoyomi-mygo/internal/config"
	"github.com/tszlznl/nanoyomi-mygo/internal/gui"
	"github.com/tszlznl/nanoyomi-mygo/internal/host"
	"github.com/tszlznl/nanoyomi-mygo/internal/store"
)

func main() {
	paths, err := config.Resolve()
	if err != nil {
		log.Fatalf("resolve paths: %v", err)
	}

	db, err := store.Open(paths.DBPath)
	if err != nil {
		log.Fatalf("open sqlite db: %v", err)
	}
	defer db.Close()

	// Start JVM extension host; if not built yet, keep UI launchable so user sees path diagnostics.
	hostClient, err := host.Start(paths.HostLauncher, paths.HostDataDir)
	if err != nil {
		log.Printf("warning: failed to start JVM host (%s): %v", paths.HostLauncher, err)
	} else {
		defer hostClient.Close()
	}

	app := gui.NewApp(paths, db, hostClient)
	if hostClient == nil && err != nil {
		app.ErrorMsg.Set("未能启动 JVM 扩展宿主，请先执行 `cd host && ./gradlew installDist` 或设置 NANO_HOST: " + err.Error())
	}

	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:             "Nano",
			Width:             1600,
			Height:            1000,
			TitleBarStyle:     mygo.TitleBarHidden,
			TitleBarHeight:    32,
			HideWindowButtons: true,
			Content:           ui.View(app.View),
		})
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
