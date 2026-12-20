package devtrace

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// System is a reading of the machine the server runs on, from /proc and
// /sys. On a machine without them (a Mac in development) Available is false.
type System struct {
	Available   bool      `json:"available"`
	CPU         float64   `json:"cpu"` // percent busy, all cores
	Cores       []float64 `json:"cores"`
	IOWait      float64   `json:"ioWait"` // percent of time waiting on disk
	Load        []float64 `json:"load"`   // 1, 5 and 15 minute averages
	CoreCount   int       `json:"coreCount"`
	TempC       *float64  `json:"tempC"`
	Throttled   *bool     `json:"throttled"`
	MemTotal    int64     `json:"memTotal"` // bytes
	MemUsed     int64     `json:"memUsed"`
	MemCache    int64     `json:"memCache"`
	SwapUsed    int64     `json:"swapUsed"`
	DiskTotal   int64     `json:"diskTotal"`
	DiskUsed    int64     `json:"diskUsed"`
	DiskPath    string    `json:"diskPath"`
	NetIn       float64   `json:"netIn"` // bytes per second
	NetOut      float64   `json:"netOut"`
	NetName     string    `json:"netName"`
	Uptime      float64   `json:"uptime"` // seconds
	Processes   []Process `json:"processes"`
	ServerStart float64   `json:"serverStart"`
}

// Process is one of the jukebox's processes.
type Process struct {
	Name   string  `json:"name"`
	CPU    float64 `json:"cpu"`
	Memory int64   `json:"memory"`
}

type cpuTimes struct{ busy, total, iowait float64 }

type reading struct {
	at    time.Time
	cpu   []cpuTimes // [0] all cores, then each core
	net   map[string][2]float64
	procs map[int]float64 // pid → cpu ticks
}

var (
	sysMu     sync.Mutex
	last      *reading
	started   = time.Now()
	watchList = map[string]string{"node": "Volumio (node)", "mpd": "MPD", "vollibrespot": "Spotify daemon", "librespot": "Spotify daemon", "go-librespot": "Spotify daemon"}
)

// ReadSystem reads the machine now; rates (CPU, network) are measured since
// the previous reading. dataPath is the folder whose disk is reported.
func ReadSystem(dataPath string) System {
	out := System{ServerStart: seconds(started), DiskPath: dataPath}
	now := readNow()
	if now == nil {
		return out
	}
	out.Available = true
	sysMu.Lock()
	prev := last
	last = now
	sysMu.Unlock()
	out.CoreCount = len(now.cpu) - 1
	if prev != nil && len(prev.cpu) == len(now.cpu) {
		for i := range now.cpu {
			total := now.cpu[i].total - prev.cpu[i].total
			if total <= 0 {
				continue
			}
			busy := round1((now.cpu[i].busy - prev.cpu[i].busy) / total * 100)
			if i == 0 {
				out.CPU = busy
				out.IOWait = round1((now.cpu[i].iowait - prev.cpu[i].iowait) / total * 100)
			} else {
				out.Cores = append(out.Cores, busy)
			}
		}
		span := now.at.Sub(prev.at).Seconds()
		best := 0.0
		for name, n := range now.net {
			p, ok := prev.net[name]
			if !ok || span <= 0 {
				continue
			}
			in, sent := (n[0]-p[0])/span, (n[1]-p[1])/span
			if n[0]+n[1] > best {
				best, out.NetName, out.NetIn, out.NetOut = n[0]+n[1], name, in, sent
			}
		}
		out.Processes = processes(prev, now, span)
	}
	if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
		for _, f := range strings.Fields(string(raw))[:3] {
			v, _ := strconv.ParseFloat(f, 64)
			out.Load = append(out.Load, v)
		}
	}
	if raw, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
		if v, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64); err == nil {
			c := round1(v / 1000)
			out.TempC = &c
		}
	}
	// The Pi's firmware reports under-voltage and throttling as bit flags.
	if raw, err := os.ReadFile("/sys/devices/platform/soc/soc:firmware/get_throttled"); err == nil {
		if v, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 16, 64); err == nil {
			throttled := v != 0
			out.Throttled = &throttled
		}
	}
	mem := meminfo()
	out.MemTotal = mem["MemTotal"]
	out.MemCache = mem["Buffers"] + mem["Cached"] + mem["SReclaimable"]
	out.MemUsed = out.MemTotal - mem["MemFree"] - out.MemCache
	out.SwapUsed = mem["SwapTotal"] - mem["SwapFree"]
	var fs syscall.Statfs_t
	if syscall.Statfs(dataPath, &fs) == nil {
		out.DiskTotal = int64(fs.Blocks) * int64(fs.Bsize)
		out.DiskUsed = out.DiskTotal - int64(fs.Bavail)*int64(fs.Bsize)
	}
	if raw, err := os.ReadFile("/proc/uptime"); err == nil {
		out.Uptime, _ = strconv.ParseFloat(strings.Fields(string(raw))[0], 64)
	}
	return out
}

func round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }

func readNow() *reading {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return nil
	}
	defer f.Close()
	r := &reading{at: time.Now(), net: map[string][2]float64{}, procs: map[int]float64{}}
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		fields := strings.Fields(scan.Text())
		if len(fields) < 8 || !strings.HasPrefix(fields[0], "cpu") {
			continue
		}
		var t cpuTimes
		for i, f := range fields[1:] {
			v, _ := strconv.ParseFloat(f, 64)
			t.total += v
			switch i {
			case 3: // idle
			case 4: // iowait
				t.iowait = v
			default:
				t.busy += v
			}
		}
		r.cpu = append(r.cpu, t)
	}
	if raw, err := os.ReadFile("/proc/net/dev"); err == nil {
		for _, line := range strings.Split(string(raw), "\n")[2:] {
			name, rest, ok := strings.Cut(line, ":")
			name = strings.TrimSpace(name)
			if !ok || name == "lo" {
				continue
			}
			f := strings.Fields(rest)
			if len(f) < 9 {
				continue
			}
			in, _ := strconv.ParseFloat(f[0], 64)
			out, _ := strconv.ParseFloat(f[8], 64)
			r.net[name] = [2]float64{in, out}
		}
	}
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, dir := range dirs {
		pid, _ := strconv.Atoi(filepath.Base(dir))
		name, ticks, ok := procStat(dir)
		if ok && (pid == os.Getpid() || watchList[name] != "") {
			r.procs[pid] = ticks
		}
	}
	return r
}

func procStat(dir string) (string, float64, bool) {
	raw, err := os.ReadFile(dir + "/stat")
	if err != nil {
		return "", 0, false
	}
	s := string(raw)
	open, end := strings.IndexByte(s, '('), strings.LastIndexByte(s, ')')
	if open < 0 || end < open {
		return "", 0, false
	}
	f := strings.Fields(s[end+1:])
	if len(f) < 13 {
		return "", 0, false
	}
	user, _ := strconv.ParseFloat(f[11], 64)
	sys, _ := strconv.ParseFloat(f[12], 64)
	return s[open+1 : end], user + sys, true
}

// clockTicks is USER_HZ, 100 on Linux on every platform the Pi runs.
const clockTicks = 100

func processes(prev, now *reading, span float64) []Process {
	byName := map[string]*Process{}
	for pid, ticks := range now.procs {
		dir := "/proc/" + strconv.Itoa(pid)
		comm, _, _ := procStat(dir)
		name := watchList[comm]
		if pid == os.Getpid() {
			name = "Fair Play"
		}
		if name == "" {
			continue
		}
		p := byName[name]
		if p == nil {
			p = &Process{Name: name}
			byName[name] = p
		}
		if before, ok := prev.procs[pid]; ok && span > 0 {
			p.CPU += (ticks - before) / clockTicks / span * 100
		}
		if raw, err := os.ReadFile(dir + "/statm"); err == nil {
			if f := strings.Fields(string(raw)); len(f) > 1 {
				pages, _ := strconv.ParseInt(f[1], 10, 64)
				p.Memory += pages * int64(os.Getpagesize())
			}
		}
	}
	out := []Process{}
	for _, p := range byName {
		p.CPU = round1(p.CPU)
		out = append(out, *p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Memory > out[j].Memory })
	return out
}

func meminfo() map[string]int64 {
	out := map[string]int64{}
	raw, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(raw), "\n") {
		key, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		v, _ := strconv.ParseInt(f[0], 10, 64)
		out[key] = v * 1024
	}
	return out
}
