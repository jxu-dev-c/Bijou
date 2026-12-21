package app

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo/ui"
)

// 安装命令行工具 (#27): the bijou command comes inside the app, beside the
// program and not with it, as a disk that takes Bijou for bijou would have
// one write over the other.

// cliLink is where the command goes on macOS.
const cliLink = "/usr/local/bin/bijou"

// brewLinks are where Homebrew links the cask's.
var brewLinks = []string{"/opt/homebrew/bin/bijou"}

// cliInstall is the row's state.
type cliInstall struct {
	busy    bool
	checked bool
	on      bool
}

// bundledCLI is the command inside the app exe runs from, "" for a build
// without it, such as go run's.
func bundledCLI(exe string) string {
	if exe == "" || strings.Contains(exe, "/AppTranslocation/") { // a place macOS made up for one run
		return ""
	}
	path := filepath.Join(filepath.Dir(exe), "cli", "bijou.exe")
	if runtime.GOOS == "darwin" {
		path = filepath.Join(filepath.Dir(filepath.Dir(exe)), "Helpers", "bijou")
	}
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	return path
}

// linkedTo reports whether link is a link to cli.
func linkedTo(link, cli string) bool {
	a, err := filepath.EvalSymlinks(link)
	if err != nil {
		return false
	}
	b, err := filepath.EvalSymlinks(cli)
	return err == nil && a == b
}

var errNotOurs = errors.New(cliLink + " 是别的程序，没有替换它")

// linkCLI makes link one to cli, and leaves what is no link of Bijou's.
func linkCLI(link, cli string) error {
	if linkedTo(link, cli) {
		return nil
	}
	if fi, err := os.Lstat(link); err == nil {
		old, err := os.Readlink(link)
		if fi.Mode()&os.ModeSymlink == 0 || err != nil || !strings.HasSuffix(old, "/Contents/Helpers/bijou") {
			return errNotOurs
		}
		if err := os.Remove(link); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		return err
	}
	return os.Symlink(cli, link)
}

// linkCLIAsAdmin has the user's password make the link, in the system's own
// dialog: /usr/local/bin is root's on a new Mac.
func linkCLIAsAdmin(link, cli string) error {
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	sh := "/bin/mkdir -p " + quote(filepath.Dir(link)) + " && /bin/ln -sfh " + quote(cli) + " " + quote(link)
	apple := `do shell script "` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(sh) + `" with administrator privileges`
	return exec.Command("/usr/bin/osascript", "-e", apple).Run()
}

// cliInstalled reports whether typing bijou runs cli.
func cliInstalled(cli string) bool {
	if runtime.GOOS == "windows" {
		return cliOnPath(filepath.Dir(cli))
	}
	for _, link := range append([]string{cliLink}, brewLinks...) {
		if linkedTo(link, cli) {
			return true
		}
	}
	return false
}

func installCLI(cli string) error {
	if runtime.GOOS == "windows" {
		return addCLIToPath(filepath.Dir(cli))
	}
	err := linkCLI(cliLink, cli)
	if errors.Is(err, os.ErrPermission) {
		return linkCLIAsAdmin(cliLink, cli)
	}
	return err
}

// cliInstallRow is 安装命令行工具, where the app has the command and the
// system a place for it.
func (a *app) cliInstallRow(c *ui.Context, row func(string, string, func())) {
	exe, _ := os.Executable()
	cli := bundledCLI(exe)
	if cli == "" || runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		return
	}
	in := &a.cliInstall
	if !in.checked {
		in.checked, in.on = true, cliInstalled(cli)
	}
	hint := "在 " + cliLink + " 建一个链接，终端里就能运行 bijou"
	if runtime.GOOS == "windows" {
		hint = "把 bijou 所在的文件夹加到你的 PATH，新开的终端里就能运行"
	}
	row("安装命令行工具", hint, func() {
		if in.on {
			ui.Text(c, tl("已安装")).FontSize(13).TextColor(pal.muted)
			return
		}
		if ui.Button(c.Key("installCLI"), tl(onOff(in.busy, "正在安装…", "安装"))).Clicked() && !in.busy {
			in.busy = true
			go func() {
				err := installCLI(cli)
				a.post(func() {
					in.busy, in.on = false, cliInstalled(cli)
					switch {
					case in.on:
						a.toast = "已安装命令行工具 bijou"
					case errors.Is(err, errNotOurs):
						a.toast = err.Error()
					default:
						a.toast = "没能安装命令行工具"
					}
				})
			}()
		}
	})
}
