package main

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io/fs"
	"math"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

type Config struct {
	Dir  string `json:"dir"`
	Port string `json:"port"`
}

var (
	config        = Config{Dir: "/media", Port: "8089"}
	server        *http.Server
	serverLock    sync.Mutex
	mainWindow    fyne.Window
	normalWinSize = fyne.NewSize(480, 220)
	expandedSize  = fyne.NewSize(680, 420)
	iconFile      = "icon.png"
)

// -------------------- 配置 --------------------
func loadConfig() {
	b, err := os.ReadFile("config.json")
	if err == nil {
		_ = json.Unmarshal(b, &config)
	}
}

func saveConfig() {
	b, _ := json.MarshalIndent(config, "", "  ")
	_ = os.WriteFile("config.json", b, 0644)
}

// -------------------- 局域网IP --------------------
func getLocalIP() string {
	ifaces, _ := net.Interfaces()
	for _, i := range ifaces {
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && !ipnet.IP.IsLoopback() && ipnet.IP.To4() != nil {
				return ipnet.IP.String()
			}
		}
	}
	return "localhost"
}

// -------------------- HTTP服务 --------------------
func startServer() {
	serverLock.Lock()
	defer serverLock.Unlock()
	if server != nil {
		return
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		files := []string{}
		filepath.WalkDir(config.Dir, func(path string, d fs.DirEntry, err error) error {
			if !d.IsDir() {
				files = append(files, strings.TrimPrefix(path, config.Dir+string(os.PathSeparator)))
			}
			return nil
		})

		html := `<!DOCTYPE html>
		<html lang="zh-CN">
		<head>
		<meta charset="UTF-8">
		<meta name="viewport" content="width=device-width, initial-scale=1.0">
		<title>文件列表</title>
		<style>
		body { font-family: Arial, sans-serif; padding: 2px; background: #f4f4f4; }
		h2 { color: #333; text-align: center; }
		ul { list-style-type: none; padding: 0; margin: 0 auto; max-width: 98%%; }
		li { margin: 6px 0; padding: 6px; background: #fff; border-radius: 4px; word-break: break-all; display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; }
		a { text-decoration: none; color: #007acc; }
		.video-link { color: #218300; }
		</style>
		</head>
		<body>
		<h2>文件列表</h2>
		<ul>`

	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f))
		escaped := strings.ReplaceAll(f, " ", "%20")
		if ext == ".mp4" || ext == ".webm" || ext == ".ogg" {
			html += fmt.Sprintf(`<li><span><a href="/file?f=%s">下载</a> <a class="video-link" href="/play?f=%s" target="_blank">播放</a>&nbsp;&nbsp;&nbsp;&nbsp;[ %s ]</span></li>`, f, escaped, escaped)
		} else {
			html += fmt.Sprintf(`<li><span><a href="/file?f=%s">下载</a>&nbsp;&nbsp;&nbsp;&nbsp;[ %s ]</span></li>`, f, escaped)
		}
	}

	html += `</ul></body></html>`
	w.Write([]byte(html))
	})

	mux.HandleFunc("/file", func(w http.ResponseWriter, r *http.Request) {
		f := r.URL.Query().Get("f")
		path := filepath.Join(config.Dir, f)
		w.Header().Set("Content-Disposition", "attachment; filename=\""+filepath.Base(f)+"\"")
		http.ServeFile(w, r, path)
	})

	mux.HandleFunc("/play", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		f := r.URL.Query().Get("f")
		escaped := strings.ReplaceAll(f, " ", "%20")
		html := fmt.Sprintf(`<!DOCTYPE html>
		<html lang="zh-CN">
		<head>
		<meta charset="UTF-8">
		<meta name="viewport" content="width=device-width, initial-scale=1.0">
		<title>播放视频</title>
		<link href="https://vjs.zencdn.net/8.5.2/video-js.css" rel="stylesheet" />
		<style>
		html, body {
		margin: 0;
		padding: 0;
		width: 100%%;
		height: 100%%;
		overflow: hidden;
		background: black;
		}
		.video-js {
		width: 100%%;
		height: 100%%;
		}
		</style>
		</head>
		<body>

		<video
		id="my-video"
		class="video-js vjs-default-skin"
		controls
		preload="auto"
		playsinline
		webkit-playsinline
		>
		<source src="/file?f=%s" type="video/mp4" />
		</video>

		<script src="https://vjs.zencdn.net/8.5.2/video.min.js"></script>
		<script>
		videojs('my-video', {
		autoplay: false,
		controls: true,
		preload: 'auto'
		});
		</script>
		</body></html>`, f, escaped)
		w.Write([]byte(html))
	})

	server = &http.Server{Addr: ":" + config.Port, Handler: mux}
	go server.ListenAndServe()
}

func stopServer() {
	serverLock.Lock()
	defer serverLock.Unlock()
	if server != nil {
		server.Shutdown(context.Background())
		server = nil
	}
}

func restartServer() {
	stopServer()
	startServer()
}

func openBrowser(url string) {
	exec.Command("xdg-open", url).Start()
}

// -------------------- 生成地球图标 --------------------
func generateIcon() {
	if _, err := os.Stat(iconFile); err == nil {
		return // 已存在
	}

	const size = 64
	img := image.NewRGBA(image.Rect(0, 0, size, size))

	// 透明底
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			img.Set(x, y, color.RGBA{0, 0, 0, 0})
		}
	}

	black := color.Black
	cx, cy := size/2, size/2
	r := size/2 - 4

	// 地球圆环
	for deg := 0; deg < 360; deg++ {
		rad := float64(deg) * math.Pi / 180
		x := cx + int(float64(r)*math.Cos(rad))
		y := cy + int(float64(r)*math.Sin(rad))
		if x >= 0 && x < size && y >= 0 && y < size {
			img.Set(x, y, black)
		}
	}

	// 简单经线
	for i := -r + 4; i <= r-4; i += r / 3 {
		for y := -r; y <= r; y++ {
			x := cx + i
			yy := cy + y
			if (x-cx)*(x-cx)+(yy-cy)*(yy-cy) <= r*r {
				img.Set(x, yy, black)
			}
		}
	}

	// 简单纬线
	for j := -r + 4; j <= r-4; j += r / 3 {
		for x := -r; x <= r; x++ {
			y := cy + j
			xx := cx + x
			if (xx-cx)*(xx-cx)+(y-cy)*(y-cy) <= r*r {
				img.Set(xx, y, black)
			}
		}
	}

	f, _ := os.Create(iconFile)
	defer f.Close()
	png.Encode(f, img)
}

// -------------------- 主程序 --------------------
func main() {
	loadConfig()
	generateIcon()
	startServer()

	a := app.NewWithID("lanfileserver")
	mainWindow = a.NewWindow("局域网文件服务")
	mainWindow.Resize(normalWinSize)

	// UI优化
	dirLabel := canvas.NewText(" " + config.Dir, color.NRGBA{R: 50, G: 50, B: 50, A: 255})
	dirLabel.TextStyle.Monospace = true
	dirLabel.Alignment = fyne.TextAlignLeading
	dirLabel.TextSize = 14
	dirContainer := container.NewMax(widget.NewLabel(""), dirLabel)
	dirContainer.Resize(fyne.NewSize(400, 30))

	urlLabel := canvas.NewText(fmt.Sprintf(" http://%s:%s", getLocalIP(), config.Port), color.NRGBA{R: 50, G: 50, B: 50, A: 255})
	urlLabel.TextStyle.Monospace = true
	urlLabel.Alignment = fyne.TextAlignLeading
	urlLabel.TextSize = 14
	urlContainer := container.NewMax(widget.NewLabel(""), urlLabel)
	urlContainer.Resize(fyne.NewSize(400, 30))

	portEntry := widget.NewEntry()
	portEntry.SetText(config.Port)

	selectBtn := widget.NewButton("选择目录", func() {
		mainWindow.Resize(expandedSize)
		d := dialog.NewFolderOpen(func(u fyne.ListableURI, err error) {
			if u != nil {
				config.Dir = u.Path()
				dirLabel.Text = " " + config.Dir
				dirLabel.Refresh()
				saveConfig()
				restartServer()
			}
			mainWindow.Resize(normalWinSize)
		}, mainWindow)
		d.Show()
	})

	saveBtn := widget.NewButton("修改端口", func() {
		config.Port = portEntry.Text
		urlLabel.Text = fmt.Sprintf(" http://%s:%s", getLocalIP(), config.Port)
		urlLabel.Refresh()
		saveConfig()
		restartServer()
		// dialog.ShowInformation("", "    配置已生效    ", mainWindow)
	})

	mainWindow.SetContent(container.NewVBox(
					// widget.NewLabel(config.Dir),
					dirContainer,
					selectBtn,
					// widget.NewLabel(fmt.Sprintf("http://%s:%s", getLocalIP(), config.Port)),
					urlContainer,
					portEntry,
					saveBtn,
	))

	// 托盘菜单
	if desk, ok := a.(desktop.App); ok {
		mShow := fyne.NewMenuItem("显示窗口", func() {
			mainWindow.Show()
			mainWindow.RequestFocus()
		})
		mOpenWeb := fyne.NewMenuItem("打开网页", func() {
			openBrowser(fmt.Sprintf("http://%s:%s", getLocalIP(), config.Port))
		})
		mQuit := fyne.NewMenuItem("退出程序", func() {
			stopServer()
			a.Quit()
		})
		desk.SetSystemTrayMenu(fyne.NewMenu("控制中心", mShow, mOpenWeb, mQuit))

		if data, err := os.ReadFile(iconFile); err == nil {
			res := fyne.NewStaticResource("icon.png", data)
			desk.SetSystemTrayIcon(res)
		} else {
			desk.SetSystemTrayIcon(theme.FyneLogo())
		}
	}

	mainWindow.SetCloseIntercept(func() {
		mainWindow.Hide()
	})

	go startServer()

	mainWindow.ShowAndRun()
}
