package main

import (
	"log"
	"os"
	"runtime"

	"github.com/qiyuanhuakai/dezirotransito/internal/app"
)

func main() {
	if runtime.GOOS == "linux" && len(os.Args) == 2 && os.Args[1] == "--install-linux-update" {
		if err := installLinuxUpdate(); err != nil {
			log.Fatal(err)
		}
		return
	}
	app.Run(app.Updates{Check: discoverUpdate, Client: updateClient})
}
