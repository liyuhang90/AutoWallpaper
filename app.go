package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/energye/systray"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"golang.org/x/sys/windows/registry"
)

//go:embed cities.json
var citiesJSONData []byte

//go:embed build/windows/icon.ico
var appIconICO []byte

const autoStartRegPath = `Software\Microsoft\Windows\CurrentVersion\Run`
const autoStartAppName = "AutoWallpaper"

// ================= 数据结构 =================

type CityRecord struct {
	Province string  `json:"province"`
	City     string  `json:"city"`
	Name     string  `json:"name"`
	Lat      float64 `json:"lat"`
	Lon      float64 `json:"lon"`
}

type CityOption struct {
	DisplayName string  `json:"display_name"`
	ShortName   string  `json:"short_name"`
	Latitude    float64 `json:"latitude"`
	Longitude   float64 `json:"longitude"`
}

type CustomSlot struct {
	StartTime string `json:"start_time"`
	Image     string `json:"image"`
}

type AppConfig struct {
	Mode                  string            `json:"mode"`
	City                  string            `json:"city"`
	Lat                   float64           `json:"lat"`
	Lon                   float64           `json:"lon"`
	CheckIntervalMinutes  int               `json:"check_interval_minutes"`
	EnableWeatherOverride bool              `json:"enable_weather_override"`
	Wallpapers            map[string]string `json:"wallpapers"`
	CustomSchedule        []CustomSlot      `json:"custom_schedule"`
}

type DashboardState struct {
	Config        AppConfig `json:"config"`
	CityFullName  string    `json:"city_full_name"`
	Temperature   float64   `json:"temperature"`
	WeatherCode   int       `json:"weather_code"`
	Sunrise       string    `json:"sunrise"`
	Sunset        string    `json:"sunset"`
	CurrentReason string    `json:"current_reason"`
	ActiveImage   string    `json:"active_image"`
	LastUpdated   string    `json:"last_updated"`
	AutoStart     bool      `json:"auto_start"`
}

type App struct {
	ctx              context.Context
	mu               sync.Mutex
	cfgPath          string
	lastWallpaper    string
	lastWeatherFetch time.Time
	isQuitting       bool
	wakeCh           chan struct{}
	state            DashboardState
	builtinCities    []CityOption
}

func NewApp() *App {
	cfgFile := "config.json"
	if exePath, err := os.Executable(); err == nil {
		cfgFile = filepath.Join(filepath.Dir(exePath), "config.json")
	}

	app := &App{
		cfgPath: cfgFile,
		wakeCh:  make(chan struct{}, 1),
	}
	app.initBuiltinCities()
	return app
}

func (a *App) initBuiltinCities() {
	var records []CityRecord
	if err := json.Unmarshal(citiesJSONData, &records); err != nil {
		return
	}
	for _, r := range records {
		var display string
		if r.City == r.Name {
			display = fmt.Sprintf("%s · %s", r.Province, r.City)
		} else {
			display = fmt.Sprintf("%s · %s · %s", r.Province, r.City, r.Name)
		}
		a.builtinCities = append(a.builtinCities, CityOption{
			DisplayName: display,
			ShortName:   r.Name,
			Latitude:    r.Lat,
			Longitude:   r.Lon,
		})
	}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.loadOrCreateConfig()
	a.applyWindowIcon()
	a.setupSystemTray()
	go a.backgroundLoop()
}

// 主动为窗口左上角及任务栏设置标准多尺寸 ICO 图标
func (a *App) applyWindowIcon() {
	icoPath := filepath.Join(os.TempDir(), "autowallpaper_app.ico")
	if err := os.WriteFile(icoPath, appIconICO, 0644); err != nil {
		return
	}

	go func() {
		time.Sleep(250 * time.Millisecond)
		user32 := syscall.NewLazyDLL("user32.dll")
		findWindow := user32.NewProc("FindWindowW")
		loadImage := user32.NewProc("LoadImageW")
		sendMessage := user32.NewProc("SendMessageW")

		titlePtr, _ := syscall.UTF16PtrFromString("AutoWallpaper")
		hwnd, _, _ := findWindow.Call(0, uintptr(unsafe.Pointer(titlePtr)))
		if hwnd == 0 {
			return
		}

		pathPtr, _ := syscall.UTF16PtrFromString(icoPath)
		hIconSmall, _, _ := loadImage.Call(0, uintptr(unsafe.Pointer(pathPtr)), 1, 16, 16, 0x10)
		hIconBig, _, _ := loadImage.Call(0, uintptr(unsafe.Pointer(pathPtr)), 1, 48, 48, 0x10)

		const WM_SETICON = 0x0080
		if hIconSmall != 0 {
			sendMessage.Call(hwnd, WM_SETICON, 0, hIconSmall)
		}
		if hIconBig != 0 {
			sendMessage.Call(hwnd, WM_SETICON, 1, hIconBig)
		}
	}()
}

// ================= 1. 系统托盘逻辑（独立 OS 线程消息循环） =================

func (a *App) setupSystemTray() {
	go func() {
		stdruntime.LockOSThread()
		systray.Run(func() {
			systray.SetIcon(appIconICO)
			systray.SetTitle("AutoWallpaper")
			systray.SetTooltip("AutoWallpaper - 智能动态壁纸")

			mShow := systray.AddMenuItem("打开主界面", "显示设置主界面")
			mCheck := systray.AddMenuItem("立即检查壁纸", "立刻刷新状态并应用壁纸")
			systray.AddSeparator()
			mQuit := systray.AddMenuItem("退出应用", "彻底退出后台服务")

			systray.SetOnClick(func(menu systray.IMenu) {
				a.showMainWindow()
			})
			systray.SetOnDClick(func(menu systray.IMenu) {
				a.showMainWindow()
			})
			systray.SetOnRClick(func(menu systray.IMenu) {
				menu.ShowMenu()
			})

			mShow.Click(func() {
				a.showMainWindow()
			})
			mCheck.Click(func() {
				go a.evaluateAndSwitch(true)
			})
			mQuit.Click(func() {
				a.isQuitting = true
				systray.Quit()
				if a.ctx != nil {
					runtime.Quit(a.ctx)
				}
			})
		}, nil)
	}()
}

func (a *App) showMainWindow() {
	if a.ctx != nil {
		runtime.WindowShow(a.ctx)
		runtime.WindowUnminimise(a.ctx)
		runtime.WindowSetAlwaysOnTop(a.ctx, true)
		runtime.WindowSetAlwaysOnTop(a.ctx, false)
	}
}

// ================= 2. 纯 Go 直连国内高精度定位与城市搜索 =================

func (a *App) AutoLocateCity() (CityOption, error) {
	prov, city, lat, lon, err := fetchDirectDomesticLocation()
	if err != nil {
		return CityOption{}, err
	}

	cleanCity := strings.TrimSpace(city)
	cleanProv := strings.TrimSpace(prov)

	if cleanProv != "" && cleanCity != "" {
		for _, item := range a.builtinCities {
			if strings.Contains(item.DisplayName, cleanProv) && strings.Contains(item.ShortName, cleanCity) {
				if lat != 0 && lon != 0 {
					item.Latitude = lat
					item.Longitude = lon
				}
				return item, nil
			}
		}
	}

	if cleanCity != "" {
		for _, item := range a.builtinCities {
			if strings.Contains(item.ShortName, cleanCity) {
				if lat != 0 && lon != 0 {
					item.Latitude = lat
					item.Longitude = lon
				}
				return item, nil
			}
		}
	}

	if lat != 0 || lon != 0 {
		nearest := a.findNearestCity(lat, lon)
		if nearest.DisplayName != "" {
			nearest.Latitude = lat
			nearest.Longitude = lon
			return nearest, nil
		}
	}

	if cleanProv != "" {
		for _, item := range a.builtinCities {
			if strings.Contains(item.DisplayName, cleanProv) {
				return item, nil
			}
		}
	}

	return CityOption{}, fmt.Errorf("未在城市库中找到定位结果: %s %s", prov, city)
}

func (a *App) findNearestCity(lat, lon float64) CityOption {
	var best CityOption
	minDist := math.MaxFloat64

	for _, item := range a.builtinCities {
		dLat := (item.Latitude - lat) * math.Pi / 180.0
		dLon := (item.Longitude - lon) * math.Pi / 180.0
		avgLat := ((item.Latitude + lat) / 2.0) * math.Pi / 180.0
		x := dLon * math.Cos(avgLat)
		dist := x*x + dLat*dLat
		if dist < minDist {
			minDist = dist
			best = item
		}
	}
	return best
}

func fetchDirectDomesticLocation() (prov string, city string, lat float64, lon float64, err error) {
	client := &http.Client{
		Transport: &http.Transport{Proxy: nil},
		Timeout:   5 * time.Second,
	}

	if resp, reqErr := client.Get("https://api.live.bilibili.com/xlive/web-room/v1/index/getIpInfo"); reqErr == nil {
		defer resp.Body.Close()
		var res struct {
			Code int `json:"code"`
			Data struct {
				Province  string          `json:"province"`
				City      string          `json:"city"`
				Latitude  json.RawMessage `json:"latitude"`
				Longitude json.RawMessage `json:"longitude"`
			} `json:"data"`
		}
		if json.NewDecoder(resp.Body).Decode(&res) == nil && res.Code == 0 && (res.Data.City != "" || res.Data.Province != "") {
			latVal := parseFlexFloat(res.Data.Latitude)
			lonVal := parseFlexFloat(res.Data.Longitude)
			return res.Data.Province, res.Data.City, latVal, lonVal, nil
		}
	}

	if resp, reqErr := client.Get("https://ip.useragentinfo.com/json"); reqErr == nil {
		defer resp.Body.Close()
		var data struct {
			Province string `json:"province"`
			City     string `json:"city"`
		}
		if json.NewDecoder(resp.Body).Decode(&data) == nil && (data.City != "" || data.Province != "") {
			return data.Province, data.City, 0, 0, nil
		}
	}

	return "", "", 0, 0, fmt.Errorf("定位失败，请检查网络连接或手动选择城市")
}

func parseFlexFloat(raw json.RawMessage) float64 {
	s := strings.Trim(string(raw), `" `)
	var v float64
	_, _ = fmt.Sscanf(s, "%f", &v)
	return v
}

func (a *App) SearchCities(keyword string) ([]CityOption, error) {
	kw := strings.TrimSpace(keyword)
	if kw == "" {
		limit := 20
		if len(a.builtinCities) < limit {
			limit = len(a.builtinCities)
		}
		return a.builtinCities[:limit], nil
	}

	cleanKw := strings.ReplaceAll(kw, "·", "")
	cleanKw = strings.ReplaceAll(cleanKw, " ", "")

	var matched []CityOption
	for _, item := range a.builtinCities {
		cleanTarget := strings.ReplaceAll(item.DisplayName, " · ", "")
		if strings.Contains(cleanTarget, cleanKw) {
			matched = append(matched, item)
			if len(matched) >= 30 {
				break
			}
		}
	}
	return matched, nil
}

// ================= 3. 开机自启动 =================

func isAutoStartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, autoStartRegPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()

	val, _, err := k.GetStringValue(autoStartAppName)
	return err == nil && val != ""
}

func (a *App) SetAutoStart(enable bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, autoStartRegPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	if !enable {
		err := k.DeleteValue(autoStartAppName)
		if err != nil && err != registry.ErrNotExist {
			return err
		}
		a.mu.Lock()
		a.state.AutoStart = false
		a.mu.Unlock()
		return nil
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := fmt.Sprintf(`"%s" --silent`, exePath)
	if err := k.SetStringValue(autoStartAppName, cmd); err != nil {
		return err
	}

	a.mu.Lock()
	a.state.AutoStart = true
	a.mu.Unlock()
	return nil
}

// ================= 其余前后端绑定方法 =================

func (a *App) GetDashboardData() DashboardState {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state.AutoStart = isAutoStartEnabled()
	return a.state
}

func (a *App) SaveAndApply(newCfg AppConfig) (DashboardState, error) {
	a.mu.Lock()
	data, err := json.MarshalIndent(newCfg, "", "  ")
	if err != nil {
		a.mu.Unlock()
		return a.state, err
	}
	if err := os.WriteFile(a.cfgPath, data, 0644); err != nil {
		a.mu.Unlock()
		return a.state, err
	}
	a.state.Config = newCfg
	a.mu.Unlock()

	a.evaluateAndSwitch(true)
	a.triggerSchedulerWake()
	return a.GetDashboardData(), nil
}

func (a *App) triggerSchedulerWake() {
	select {
	case a.wakeCh <- struct{}{}:
	default:
	}
}

func (a *App) SelectImageFile() (string, error) {
	return runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择壁纸图片",
		Filters: []runtime.FileFilter{
			{
				DisplayName: "图片文件 (*.jpg;*.jpeg;*.png;*.webp)",
				Pattern:     "*.jpg;*.jpeg;*.png;*.webp",
			},
		},
	})
}

func (a *App) GetImagePreview(imagePath string) string {
	if imagePath == "" {
		return ""
	}
	data, err := os.ReadFile(imagePath)
	if err != nil {
		return ""
	}
	mimeType := http.DetectContentType(data)
	return fmt.Sprintf("data:%s;base64,%s", mimeType, base64.StdEncoding.EncodeToString(data))
}

// ================= 核心后台精准调度与壁纸切换 =================

func (a *App) loadOrCreateConfig() {
	a.mu.Lock()
	defer a.mu.Unlock()

	a.state.AutoStart = isAutoStartEnabled()

	if _, err := os.Stat(a.cfgPath); os.IsNotExist(err) {
		defaultCfg := AppConfig{
			Mode:                  "auto",
			City:                  "江苏省 · 镇江市",
			Lat:                   32.2109,
			Lon:                   119.4551,
			CheckIntervalMinutes:  5,
			EnableWeatherOverride: true,
			Wallpapers: map[string]string{
				"dawn":  "",
				"day":   "",
				"dusk":  "",
				"night": "",
				"rain":  "",
				"snow":  "",
			},
			CustomSchedule: []CustomSlot{
				{StartTime: "07:00", Image: ""},
				{StartTime: "12:00", Image: ""},
				{StartTime: "18:00", Image: ""},
				{StartTime: "21:00", Image: ""},
			},
		}
		data, _ := json.MarshalIndent(defaultCfg, "", "  ")
		_ = os.WriteFile(a.cfgPath, data, 0644)
		a.state.Config = defaultCfg
		return
	}

	if data, err := os.ReadFile(a.cfgPath); err == nil {
		var cfg AppConfig
		if json.Unmarshal(data, &cfg) == nil {
			a.state.Config = cfg
		}
	}
}

func (a *App) backgroundLoop() {
	a.evaluateAndSwitch(true)

	for {
		waitDur := a.computeNextWaitDuration()
		timer := time.NewTimer(waitDur)

		select {
		case <-timer.C:
			a.evaluateAndSwitch(false)
		case <-a.wakeCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		}
	}
}

func (a *App) computeNextWaitDuration() time.Duration {
	a.mu.Lock()
	cfg := a.state.Config
	a.mu.Unlock()

	now := time.Now()

	if cfg.Mode == "custom" {
		if len(cfg.CustomSchedule) == 0 {
			return 1 * time.Minute
		}

		var earliestNext time.Time
		for _, slot := range cfg.CustomSchedule {
			parts := strings.Split(slot.StartTime, ":")
			if len(parts) != 2 {
				continue
			}
			var hh, mm int
			if _, err := fmt.Sscanf(slot.StartTime, "%d:%d", &hh, &mm); err != nil {
				continue
			}

			candidate := time.Date(now.Year(), now.Month(), now.Day(), hh, mm, 0, 0, now.Location())
			if !candidate.After(now) {
				candidate = candidate.Add(24 * time.Hour)
			}

			if earliestNext.IsZero() || candidate.Before(earliestNext) {
				earliestNext = candidate
			}
		}

		if !earliestNext.IsZero() {
			return earliestNext.Sub(now) + 50*time.Millisecond
		}
		return 1 * time.Minute
	}

	interval := cfg.CheckIntervalMinutes
	if interval <= 0 {
		interval = 5
	}
	return time.Duration(interval) * time.Minute
}

func (a *App) evaluateAndSwitch(forceWeatherRefresh bool) {
	a.mu.Lock()
	cfg := a.state.Config
	temp := a.state.Temperature
	wCode := a.state.WeatherCode
	sunriseStr := a.state.Sunrise
	sunsetStr := a.state.Sunset
	lastWeather := a.lastWeatherFetch
	a.mu.Unlock()

	now := time.Now()
	var targetImg, reason string

	lat, lon := cfg.Lat, cfg.Lon
	fullName := cfg.City

	if lat == 0 && lon == 0 && cfg.City != "" {
		if opts, err := a.SearchCities(cfg.City); err == nil && len(opts) > 0 {
			lat, lon = opts[0].Latitude, opts[0].Longitude
			fullName = opts[0].DisplayName
		}
	}

	if cfg.Mode == "custom" {
		targetImg, reason = decideCustom(cfg, now)
		if targetImg != "" {
			absTarget, _ := filepath.Abs(targetImg)
			if absTarget != a.lastWallpaper {
				if err := setWindowsWallpaper(absTarget); err == nil {
					a.lastWallpaper = absTarget
				} else {
					reason += fmt.Sprintf(" (切换失败: %v)", err)
				}
			}
		} else if reason == "" {
			reason = "未配置当前时段壁纸"
		}
	}

	needWeather := cfg.Mode == "auto" || forceWeatherRefresh || time.Since(lastWeather) >= 15*time.Minute
	if needWeather && (lat != 0 || lon != 0) {
		if w, err := getWeatherAndSun(lat, lon); err == nil {
			temp = w.Current.Temperature
			wCode = w.Current.WeatherCode
			lastWeather = now
			if len(w.Daily.Sunrise) > 0 && len(w.Daily.Sunset) > 0 {
				sr, _ := time.ParseInLocation("2006-01-02T15:04", w.Daily.Sunrise[0], now.Location())
				ss, _ := time.ParseInLocation("2006-01-02T15:04", w.Daily.Sunset[0], now.Location())
				sunriseStr = sr.Format("15:04")
				sunsetStr = ss.Format("15:04")

				if cfg.Mode == "auto" {
					targetImg, reason = decideAuto(cfg, wCode, temp, now, sr, ss)
				}
			}
		} else if cfg.Mode == "auto" {
			reason = "天气接口请求超时"
		}
	}

	if cfg.Mode == "auto" {
		if targetImg != "" {
			absTarget, _ := filepath.Abs(targetImg)
			if absTarget != a.lastWallpaper {
				if err := setWindowsWallpaper(absTarget); err == nil {
					a.lastWallpaper = absTarget
				} else {
					reason += fmt.Sprintf(" (切换失败: %v)", err)
				}
			}
		} else if reason == "" {
			reason = "未配置当前时段壁纸"
		}
	}

	a.mu.Lock()
	a.state.CityFullName = fullName
	a.state.Temperature = temp
	a.state.WeatherCode = wCode
	a.state.Sunrise = sunriseStr
	a.state.Sunset = sunsetStr
	a.state.CurrentReason = reason
	a.state.ActiveImage = targetImg
	a.state.LastUpdated = now.Format("15:04:05")
	a.state.AutoStart = isAutoStartEnabled()
	a.lastWeatherFetch = lastWeather
	a.mu.Unlock()

	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "dashboard-updated", a.GetDashboardData())
	}
}

func decideAuto(cfg AppConfig, code int, temp float64, now, sunrise, sunset time.Time) (string, string) {
	if cfg.EnableWeatherOverride {
		if (code >= 51 && code <= 67) || (code >= 80 && code <= 82) || (code >= 95 && code <= 99) {
			if cfg.Wallpapers["rain"] != "" {
				return cfg.Wallpapers["rain"], fmt.Sprintf("雨天联动 (%.1f°C)", temp)
			}
		}
		if (code >= 71 && code <= 77) || (code >= 85 && code <= 86) {
			if cfg.Wallpapers["snow"] != "" {
				return cfg.Wallpapers["snow"], fmt.Sprintf("雪天联动 (%.1f°C)", temp)
			}
		}
	}

	dawnStart, dawnEnd := sunrise.Add(-30*time.Minute), sunrise.Add(45*time.Minute)
	duskStart, duskEnd := sunset.Add(-45*time.Minute), sunset.Add(30*time.Minute)

	period, label := "night", "夜晚"
	switch {
	case now.After(dawnStart) && now.Before(dawnEnd):
		period, label = "dawn", "黎明"
	case now.After(dawnEnd) && now.Before(duskStart):
		period, label = "day", "白天"
	case now.After(duskStart) && now.Before(duskEnd):
		period, label = "dusk", "黄昏"
	}
	return cfg.Wallpapers[period], fmt.Sprintf("自动时段 · %s", label)
}

func decideCustom(cfg AppConfig, now time.Time) (string, string) {
	if len(cfg.CustomSchedule) == 0 {
		return "", "自定义时间表为空"
	}
	slots := make([]CustomSlot, len(cfg.CustomSchedule))
	copy(slots, cfg.CustomSchedule)
	sort.Slice(slots, func(i, j int) bool { return slots[i].StartTime < slots[j].StartTime })

	cur := now.Format("15:04")
	chosen := slots[len(slots)-1]
	for _, s := range slots {
		if cur >= s.StartTime {
			chosen = s
		}
	}
	return chosen.Image, fmt.Sprintf("自定义时间表 (%s 起)", chosen.StartTime)
}

// ================= API 与 Windows 原生平滑壁纸切换 =================

type WeatherResp struct {
	Current struct {
		Temperature float64 `json:"temperature_2m"`
		WeatherCode int     `json:"weather_code"`
	} `json:"current"`
	Daily struct {
		Sunrise []string `json:"sunrise"`
		Sunset  []string `json:"sunset"`
	} `json:"daily"`
}

func getWeatherAndSun(lat, lon float64) (*WeatherResp, error) {
	apiURL := fmt.Sprintf("https://api.open-meteo.com/v1/forecast?latitude=%.4f&longitude=%.4f&current=temperature_2m,weather_code&daily=sunrise,sunset&timezone=auto&forecast_days=1", lat, lon)
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Get(apiURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var weather WeatherResp
	err = json.NewDecoder(resp.Body).Decode(&weather)
	return &weather, err
}

type winGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

func releaseCOMObject(ptr uintptr) {
	if ptr == 0 {
		return
	}
	vtable := *(*uintptr)(unsafe.Pointer(ptr))
	ptrSize := unsafe.Sizeof(uintptr(0))
	releaseFn := *(*uintptr)(unsafe.Pointer(vtable + 2*ptrSize))
	_, _, _ = syscall.SyscallN(releaseFn, ptr)
}

// 优先调用 Windows 原生 IDesktopWallpaper::SetWallpaper 触发平滑淡入淡出过渡，失败时自动回退至 SystemParametersInfoW
func setWindowsWallpaper(absPath string) error {
	if _, err := os.Stat(absPath); os.IsNotExist(err) {
		return fmt.Errorf("文件不存在")
	}
	pathPtr, err := syscall.UTF16PtrFromString(absPath)
	if err != nil {
		return err
	}

	if setDesktopWallpaperSmooth(pathPtr) == nil {
		return nil
	}

	user32 := syscall.NewLazyDLL("user32.dll")
	proc := user32.NewProc("SystemParametersInfoW")
	ret, _, callErr := proc.Call(0x0014, 0, uintptr(unsafe.Pointer(pathPtr)), 0x01|0x02)
	if ret == 0 {
		return callErr
	}
	return nil
}

func setDesktopWallpaperSmooth(pathPtr *uint16) error {
	stdruntime.LockOSThread()
	defer stdruntime.UnlockOSThread()

	ole32 := syscall.NewLazyDLL("ole32.dll")
	coInitializeEx := ole32.NewProc("CoInitializeEx")
	coUninitialize := ole32.NewProc("CoUninitialize")
	coCreateInstance := ole32.NewProc("CoCreateInstance")

	// COINIT_APARTMENTTHREADED = 0x2
	hr, _, _ := coInitializeEx.Call(0, 0x2)
	if hr == 0 || hr == 1 {
		defer coUninitialize.Call()
	}

	// CLSID_DesktopWallpaper: {C2CF3110-460E-4fc1-B9D0-8A1C0C9CC4BD}
	clsid := winGUID{
		Data1: 0xC2CF3110,
		Data2: 0x460E,
		Data3: 0x4fc1,
		Data4: [8]byte{0xB9, 0xD0, 0x8A, 0x1C, 0x0C, 0x9C, 0xC4, 0xBD},
	}
	// IID_IDesktopWallpaper: {B92B56A9-8B55-4E14-9A89-0199BBB6F93B}
	iid := winGUID{
		Data1: 0xB92B56A9,
		Data2: 0x8B55,
		Data3: 0x4E14,
		Data4: [8]byte{0x9A, 0x89, 0x01, 0x99, 0xBB, 0xB6, 0xF9, 0x3B},
	}

	var dwPtr uintptr
	// CLSCTX_LOCAL_SERVER = 0x4
	hr, _, _ = coCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsid)),
		0,
		0x4,
		uintptr(unsafe.Pointer(&iid)),
		uintptr(unsafe.Pointer(&dwPtr)),
	)
	if hr != 0 || dwPtr == 0 {
		return fmt.Errorf("CoCreateInstance failed: 0x%x", hr)
	}
	defer releaseCOMObject(dwPtr)

	vtable := *(*uintptr)(unsafe.Pointer(dwPtr))
	ptrSize := unsafe.Sizeof(uintptr(0))
	// vtable[3]: SetWallpaper
	setWallpaperFn := *(*uintptr)(unsafe.Pointer(vtable + 3*ptrSize))
	hr, _, _ = syscall.SyscallN(setWallpaperFn, dwPtr, 0, uintptr(unsafe.Pointer(pathPtr)))
	if hr != 0 {
		return fmt.Errorf("SetWallpaper failed: 0x%x", hr)
	}
	return nil
}
