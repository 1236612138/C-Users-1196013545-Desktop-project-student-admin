package main

import (
	"embed"
	"log"

	"student-admin/backend"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:ui
var assets embed.FS

func main() {
	// 初始化数据库
	store, err := backend.NewStore("root:1196013545@tcp(127.0.0.1:3306)/university?parseTime=true&loc=Local&charset=utf8mb4")
	if err != nil {
		log.Fatal("❌ 数据库连接失败:", err)
	}

	// 初始化业务服务层
	svc := backend.NewService(store)

	// 🚀 启动轻量级 HTTP API 服务（提供给 k6 压测、curl 调用）
	// API 端口默认 8080，可以换成其它端口避免冲突
	backend.StartHTTPAPI(svc, ":8080")

	// ✅ 启动 Wails UI
	err = wails.Run(&options.App{
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		Bind: []interface{}{svc},
	})
	if err != nil {
		log.Fatal(err)
	}
}
