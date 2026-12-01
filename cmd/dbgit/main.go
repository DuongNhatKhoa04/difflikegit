// Command dbgit — quản lý phiên bản database SQLite giống git.
//
// Đây là composition root: khởi tạo hạ tầng (SQLite, kho .dbgit) và tiêm vào
// tầng usecase, rồi giao cho giao diện CLI / Web.
package main

import (
	"os"

	"github.com/duongnhatkhoa04/difflikegit/internal/infrastructure/sqlitedb"
	"github.com/duongnhatkhoa04/difflikegit/internal/infrastructure/store"
	"github.com/duongnhatkhoa04/difflikegit/internal/interfaces/cli"
	"github.com/duongnhatkhoa04/difflikegit/internal/interfaces/web"
	"github.com/duongnhatkhoa04/difflikegit/internal/usecase"
)

func main() {
	app := usecase.NewApp(usecase.Deps{
		DB:      sqlitedb.NewGateway(),
		Backup:  sqlitedb.FileBackup{Keep: 20},
		Storage: store.NewFactory(),
		Clock:   usecase.SystemClock{},
	})
	wd, _ := os.Getwd()
	ctx := &cli.Context{
		App: app,
		Out: os.Stdout,
		Err: os.Stderr,
		Cwd: wd,
		Serve: func(addr string, openBrowser bool) error {
			return web.NewServer(app).ListenAndServe(addr, openBrowser)
		},
	}
	code := cli.Main(ctx, os.Args[1:])
	_ = app.Close() // os.Exit bỏ qua defer nên đóng repo trước
	os.Exit(code)
}
