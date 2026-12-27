// rclicli is a two-panel terminal file commander built on top of rclone.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/petikvx/rclicli/internal/rc"
	"github.com/petikvx/rclicli/internal/ui"
)

// version is set at build time: go build -ldflags "-X main.version=1.2.3".
var version = "dev"

func main() {
	rcloneBin := flag.String("rclone", "rclone", "chemin du binaire rclone")
	config := flag.String("config", "", "fichier de config rclone (défaut : celui de rclone)")
	showVersion := flag.Bool("version", false, "affiche la version et quitte")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage : %s [options] [gauche] [droite]\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  ex : %s /home/moi scw:bucket/photos\n\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if *showVersion {
		fmt.Println("rclicli", version)
		return
	}

	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	left, right := cwd, home
	if flag.NArg() > 0 {
		left = flag.Arg(0)
	}
	if flag.NArg() > 1 {
		right = flag.Arg(1)
	}

	d, err := rc.Start(context.Background(), rc.StartOptions{Rclone: *rcloneBin, Config: *config})
	if err != nil {
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}
	defer d.Stop()

	m := ui.New(d.Client, rc.ParseLocation(left, cwd), rc.ParseLocation(right, cwd))
	m.SetLogs(d.Logs)
	if _, err := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion()).Run(); err != nil {
		d.Stop()
		fmt.Fprintln(os.Stderr, "erreur :", err)
		os.Exit(1)
	}
}
