package sys

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Snapshot struct {
	Date            string
	SystemSizeBytes int64
	FreePercent     float64
	FreePages       int
	Purgeable       int
	SwapIns         int
	SwapOuts        int
	Compressor      int
	WiredPages      int
	SwapUsedMB      float64
	TopConsumers    []Consumer
	Warnings        []string
}

type Consumer struct {
	PID    int
	CPUPct float64
	MemPct float64
	RSSMB  float64
	Name   string
}

// FindLlamaServerPort discovers the TCP port the llama-server process is listening on (0 if not found).
func FindLlamaServerPort() (int, error) {
	return findListenerPort("llama-ser")
}

// FindOllamaPort discovers the TCP port the ollama process is listening on (0 if not found).
// When multiple ollama listeners exist, it probes each with /api/tags and returns
// the one that responds as a healthy Ollama server.
func FindOllamaPort() (int, error) {
	// Prefer an explicit OLLAMA_HOST env var if it points at a loopback port.
	if h := os.Getenv("OLLAMA_HOST"); h != "" {
		if p := portFromHostURL(h); p != 0 {
			return p, nil
		}
	}
	// Fast path: default port is usually right.
	if isHealthyOllama("http://127.0.0.1:11434") {
		return 11434, nil
	}
	// Otherwise scan all ollama listeners and probe each.
	all, err := exec.Command("lsof", "-nP", "-iTCP", "-sTCP:LISTEN").Output()
	if err != nil {
		return 0, fmt.Errorf("lsof unavailable: %w", err)
	}
	raw := strings.Split(string(all), "\n")
	joined := make([]string, 0, len(raw))
	for _, line := range raw {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, " ") && len(joined) > 0 {
			joined[len(joined)-1] += line
			continue
		}
		joined = append(joined, line)
	}
	seen := map[int]bool{}
	for _, line := range joined {
		if !strings.Contains(line, "ollama") {
			continue
		}
		re := regexp.MustCompile(`:(\d+)\s*\(LISTEN\)`)
		if m := re.FindStringSubmatch(line); len(m) >= 2 {
			port, _ := strconv.Atoi(m[1])
			if port <= 0 || seen[port] {
				continue
			}
			seen[port] = true
			if isHealthyOllama(fmt.Sprintf("http://127.0.0.1:%d", port)) {
				return port, nil
			}
		}
	}
	// Fall back to default port even if unhealthy; the caller will get a clear error.
	return 11434, nil
}

func isHealthyOllama(baseURL string) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(baseURL + "/api/tags")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

// IsHealthyFermion reports whether a Fermion Research server answers
// GET /v1/models with 200. Used by auto-discovery to detect a fermion
// server on the default port.
func IsHealthyFermion(baseURL string) bool {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(strings.TrimRight(baseURL, "/") + "/v1/models")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode == http.StatusOK
}

// findListenerPort parses `lsof -nP -iTCP -sTCP:LISTEN` output for the first
// listener whose COMMAND column contains needle. lsof wraps long NAME fields
// across lines, so we join lines that start with whitespace.
func findListenerPort(needle string) (int, error) {
	all, err := exec.Command("lsof", "-nP", "-iTCP", "-sTCP:LISTEN").Output()
	if err != nil {
		return 0, fmt.Errorf("lsof unavailable: %w", err)
	}
	// Re-join lines that are wrapped continuations (start with whitespace and
	// don't contain a LISTEN keyword on the same line).
	raw := strings.Split(string(all), "\n")
	joined := make([]string, 0, len(raw))
	for _, line := range raw {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, " ") && len(joined) > 0 {
			joined[len(joined)-1] += line
			continue
		}
		joined = append(joined, line)
	}
	for _, line := range joined {
		if !strings.Contains(line, needle) {
			continue
		}
		// NAME is like "TCP 127.0.0.1:11434 (LISTEN)" or "TCP *:60549 (LISTEN)".
		re := regexp.MustCompile(`:(\d+)\s*\(LISTEN\)`)
		if m := re.FindStringSubmatch(line); len(m) >= 2 {
			port, _ := strconv.Atoi(m[1])
			if port > 0 {
				return port, nil
			}
		}
	}
	return 0, fmt.Errorf("no %s listener found", needle)
}

func portFromHostURL(host string) int {
	// host like "http://127.0.0.1:11434" or "127.0.0.1:11434" or "localhost:11434"
	h := strings.TrimPrefix(host, "http://")
	h = strings.TrimPrefix(h, "https://")
	h = strings.TrimSuffix(h, "/")
	_, port, err := net.SplitHostPort(h)
	if err != nil {
		// maybe just a port?
		if p, err := strconv.Atoi(h); err == nil {
			return p
		}
		return 0
	}
	p, _ := strconv.Atoi(port)
	return p
}

func Gather() (*Snapshot, error) {
	s := &Snapshot{Date: time.Now().Format(time.RFC3339)}
	gatherMemoryPressure(s)
	gatherSwap(s)
	gatherTop(s)
	return s, nil
}

func gatherMemoryPressure(s *Snapshot) {
	out, err := exec.Command("memory_pressure").Output()
	if err != nil {
		s.Warnings = append(s.Warnings, "memory_pressure unavailable")
		return
	}
	s.Warnings = nil
	text := string(out)
	s.SystemSizeBytes = int64(extractFloat(text, `system has ([\d]+)`))
	s.FreePercent = extractFloat(text, `System-wide memory free percentage: ([\d.]+)%`)
	s.FreePages = int(extractFloat(text, `Pages free: (\d+)`))
	s.Purgeable = int(extractFloat(text, `Pages purgeable: (\d+)`))
	s.SwapIns = int(extractFloat(text, `Swapins: (\d+)`))
	s.SwapOuts = int(extractFloat(text, `Swapouts: (\d+)`))
	s.Compressor = int(extractFloat(text, `Pages used by compressor: (\d+)`))
	s.WiredPages = int(extractFloat(text, `Pages wired down: (\d+)`))
}

func gatherSwap(s *Snapshot) {
	out, err := exec.Command("sysctl", "-n", "vm.swapusage").Output()
	if err != nil {
		return // sysctl may be unavailable (unrestricted environments)
	}
	// e.g. "total = 2048.00M  used = 0.00M  free = 2048.00M"
	re := regexp.MustCompile(`used = ([\d.]+)M`)
	if m := re.FindStringSubmatch(string(out)); len(m) == 2 {
		v, _ := strconv.ParseFloat(m[1], 64)
		s.SwapUsedMB = v
	}
}

func gatherTop(s *Snapshot) {
	out, err := exec.Command("ps", "-axo", "pid,pcpu,pmem,rss,comm").Output()
	if err != nil {
		s.Warnings = append(s.Warnings, "ps unavailable")
		return
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	if len(lines) < 2 {
		return
	}
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		pid := 0
		fmt.Sscan(fields[0], &pid)
		var cpu, mem, rss float64
		fmt.Sscan(fields[1], &cpu)
		fmt.Sscan(fields[2], &mem)
		fmt.Sscan(fields[3], &rss)
		// comm may contain spaces; rejoin the remainder
		name := strings.Join(fields[4:], " ")
		s.TopConsumers = append(s.TopConsumers, Consumer{pid, cpu, mem, rss / 1024, name})
	}
	// sort desc by rss MB and keep top 10
	sortConsumers(s.TopConsumers)
	if len(s.TopConsumers) > 10 {
		s.TopConsumers = s.TopConsumers[:10]
	}
}

func sortConsumers(c []Consumer) {
	// simple insertion sort by RSS (top consumers)
	for i := 1; i < len(c); i++ {
		j := i
		for j > 0 && c[j].RSSMB > c[j-1].RSSMB {
			c[j], c[j-1] = c[j-1], c[j]
			j--
		}
	}
}

func extractFloat(s, pattern string) float64 {
	re := regexp.MustCompile(pattern)
	m := re.FindStringSubmatch(s)
	if len(m) < 2 {
		return 0
	}
	v, _ := strconv.ParseFloat(m[1], 64)
	return v
}

func (s *Snapshot) Render() string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("Date         %s\n", s.Date))
	b.WriteString(fmt.Sprintf("System       %.1f GiB\n", float64(s.SystemSizeBytes)/1024/1024/1024))
	b.WriteString(fmt.Sprintf("Free         %.1f%%  (%d pages free, %d purgeable)\n", s.FreePercent, s.FreePages, s.Purgeable))
	b.WriteString(fmt.Sprintf("Swap I/O     \u2192 %d  in / %d out (%.0f MB used)\n", s.SwapIns, s.SwapOuts, s.SwapUsedMB))
	b.WriteString(fmt.Sprintf("Compressor   %d pages  Wired %d pages\n", s.Compressor, s.WiredPages))
	if len(s.Warnings) > 0 {
		b.WriteString(fmt.Sprintf("Warnings     %s\n", strings.Join(s.Warnings, "; ")))
	}
	b.WriteString("\nTop consumers:\n")
	for _, c := range s.TopConsumers {
		b.WriteString(fmt.Sprintf("  %-8d  %5.1f%% cpu   %5.1f%% mem   %6.0f MB   %s\n",
			c.PID, c.CPUPct, c.MemPct, c.RSSMB, c.Name))
	}
	return b.String()
}
