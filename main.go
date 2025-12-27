package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ======================== Entry ========================

func main() {
	fmt.Println("[STAGE] arduino-debug proxy start")
	logInvocation(os.Args)

	args := os.Args[1:]
	fmt.Println("[INFO ] argv count:", len(args))

	// Ardublockly upload → ino → main.cpp
	if isArdublocklyUpload(args) {
		fmt.Println("[STAGE] detected Ardublockly upload")

		exeDir := mustExeDir()
		pioProjectDir := filepath.Join(exeDir, "pio-project")

		fmt.Println("[INFO ] exeDir =", exeDir)
		fmt.Println("[INFO ] pioProjectDir =", pioProjectDir)
		fmt.Println("[INFO ] ino arg =", args[0])

		err := convertInoToMainCpp(args[0], pioProjectDir)
		if err != nil {
			fmt.Println("[ERR  ] ino → main.cpp failed:", err)
			os.Exit(0)
		}
		fmt.Println("[OK   ] ino converted to PlatformIO main.cpp")
	}

	if isForbiddenPostAction(args) {
		fmt.Println("[STAGE] forbidden post action detected, exit")
		os.Exit(0)
	}

	if shouldRouteToPlatformIO(args) {
		fmt.Println("[STAGE] route to PlatformIO backend")
		runPlatformIO(args)
		return
	}

	fmt.Println("[STAGE] fallback to real arduino_debug")
	runRealArduinoDebug(args)
}

// ======================== Routing ========================

func shouldRouteToPlatformIO(args []string) bool {
	for _, a := range args {
		la := strings.ToLower(a)

		// 明確屬於 upload / program 類行為
		if la == "upload" || la == "program" {
			return true
		}

		// 有 port 或 fqbn，幾乎一定是 build/upload
		if strings.HasPrefix(la, "--port") {
			return true
		}
		if strings.HasPrefix(la, "--fqbn") {
			return true
		}
	}
	return false
}

func isForbiddenPostAction(args []string) bool {
	for _, a := range args {
		la := strings.ToLower(a)

		switch {
		case la == "--info",
			la == "--version",
			la == "--get-pref",
			la == "board",
			la == "list",
			la == "monitor":
			return true
		}

		if strings.Contains(la, "get") || strings.Contains(la, "info") {
			return true
		}
	}
	return false
}

// ======================== PlatformIO Backend ========================

func runPlatformIO(origArgs []string) {
	fmt.Println("[STAGE] PlatformIO backend start")

	exeDir := mustExeDir()
	fmt.Println("[INFO ] exeDir =", exeDir)

	pioExe := findPioExe(exeDir)
	fmt.Println("[INFO ] pioExe =", pioExe)

	projectDir := filepath.Join(exeDir, "pio-project")
	fmt.Println("[INFO ] projectDir =", projectDir)

	if !exists(projectDir) {
		fmt.Println("[ERR  ] pio-project not found")
		fatal("pio-project not found next to arduino-debug.exe")
	}

	port := extractPort(origArgs)
	env := extractEnvFromFQBN(origArgs)

	fmt.Println("[INFO ] extracted port =", port)
	fmt.Println("[INFO ] extracted env  =", env)

	if env == "" {
		fmt.Println("[WARN ] env not resolved, skip PlatformIO")
		os.Exit(0)
	}

	cmdArgs := []string{"run", "-t", "upload", "-e", env}
	if port != "" {
		cmdArgs = append(cmdArgs, "--upload-port", port)
	}

	fmt.Println("[INFO ] pio cmd =", pioExe, strings.Join(cmdArgs, " "))

	cmd := exec.Command(pioExe, cmdArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Dir = projectDir

	err := cmd.Run()
	fmt.Println("[STAGE] PlatformIO finished")
	exitWith(err)
}

// ======================== Arduino Debug Backend ========================

func runRealArduinoDebug(origArgs []string) {
	exeDir := mustExeDir()
	realExe := filepath.Join(exeDir, "arduino_debug_real.exe")

	if !exists(realExe) {
		fatal("arduino_debug.exe not found")
	}

	cmd := exec.Command(realExe, origArgs...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Dir = exeDir

	err := cmd.Run()
	exitWith(err)
}

// ======================== Arg Extractors ========================

func extractPort(args []string) string {
	for i := 0; i < len(args); i++ {
		a := strings.ToLower(args[i])

		// --port COM3
		if a == "--port" && i+1 < len(args) {
			return args[i+1]
		}

		// --port=COM3
		if strings.HasPrefix(a, "--port=") {
			return args[i][7:]
		}
	}
	return ""
}

func extractEnvFromFQBN(args []string) string {
	for i := 0; i < len(args); i++ {
		a := strings.ToLower(args[i])

		if a == "--fqbn" && i+1 < len(args) {
			return fqbnToEnv(args[i+1])
		}
		if strings.HasPrefix(a, "--fqbn=") {
			return fqbnToEnv(args[i][7:])
		}
		if strings.HasPrefix(a, "--board") {
			return fqbnToEnv(args[i+1])
		}
	}
	return ""
}

// ⚠️ 你之後最常改的地方：fqbn ↔ PlatformIO env
func fqbnToEnv(fqbn string) string {
	f := strings.ToLower(fqbn)
	fmt.Println("[STAGE] FQBN match")
	fmt.Println("[INFO ] fqbn =", f)

	switch {
	case strings.Contains(f, "arduino:avr:uno"):
		return "uno"
	case strings.Contains(f, "arduino:avr:nano"):
		return "nano"
	case strings.Contains(f, "arduino:avr:mega"):
		return "mega"
	case strings.Contains(f, "arduino:renesas_uno:minima"):
		return "r4_minima"
	case strings.Contains(f, "arduino:renesas_uno:wifi"):
		return "r4_wifi"
	case strings.Contains(f, "esp32:esp32:nodemcu-32s"):
		return "esp32"
	default:
		fmt.Println("[WARN ] fqbn not matched to any env")
		return ""
	}
}

// ======================== Helpers ========================

func mustExeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

func findPioExe(exeDir string) string {
	local := filepath.Join(exeDir, "pio", "pio.exe")
	if exists(local) {
		return local
	}
	return "pio" // fallback to PATH
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func exitWith(err error) {
	if err == nil {
		os.Exit(0)
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		os.Exit(exitErr.ExitCode())
	}
	os.Exit(1)
}

func fatal(msg string) {
	os.Stderr.WriteString("arduino-debug proxy error: " + msg + "\n")
	os.Exit(2)
}

// logging

func logInvocation(args []string) {
	// log 檔固定放在 proxy 同層
	exe, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(exe)
	logPath := filepath.Join(dir, "arduino-debug.log")

	f, err := os.OpenFile(
		logPath,
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0644,
	)
	if err != nil {
		return
	}
	defer f.Close()

	// 時間戳
	now := time.Now().Format("2006-01-02 15:04:05.000")

	f.WriteString("[" + now + "]\n")
	f.WriteString("PID: " + strconv.Itoa(os.Getpid()) + "\n")

	for i, a := range args {
		f.WriteString(
			"argv[" + strconv.Itoa(i) + "] = " + a + "\n",
		)
	}
	f.WriteString("\n")
}

// ino file to platformio project
func isArdublocklyUpload(args []string) bool {
	if len(args) < 2 {
		return false
	}

	if !strings.HasSuffix(strings.ToLower(args[0]), ".ino") {
		return false
	}

	for _, a := range args {
		if a == "--upload" {
			return true
		}
	}
	return false
}

func convertInoToMainCpp(inoArg string, pioProjectDir string) error {
	fmt.Println("[STAGE] convert ino → main.cpp")

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	fmt.Println("[INFO ] cwd =", cwd)

	inoPath := inoArg
	if !filepath.IsAbs(inoPath) {
		inoPath = filepath.Join(cwd, inoArg)
	}
	inoPath = filepath.Clean(inoPath)

	fmt.Println("[INFO ] resolved inoPath =", inoPath)

	data, err := os.ReadFile(inoPath)
	if err != nil {
		fmt.Println("[ERR  ] read ino failed:", err)
		return err
	}
	fmt.Println("[OK   ] ino file loaded")

	ino := string(data)

	protos := extractPrototypes(ino)
	fmt.Println("[INFO ] prototype count =", strings.Count(protos, ";"))

	var builder strings.Builder
	builder.WriteString("#include <Arduino.h>\n\n")

	if protos != "" {
		builder.WriteString("// Auto-generated prototypes\n")
		builder.WriteString(protos + "\n\n")
		fmt.Println("[OK   ] prototypes injected")
	}

	builder.WriteString(ino)

	srcDir := filepath.Join(pioProjectDir, "src")
	fmt.Println("[INFO ] srcDir =", srcDir)

	if err := os.MkdirAll(srcDir, 0755); err != nil {
		fmt.Println("[ERR  ] mkdir src failed:", err)
		return err
	}

	mainCppPath := filepath.Join(srcDir, "main.cpp")
	fmt.Println("[INFO ] write main.cpp =", mainCppPath)

	err = os.WriteFile(mainCppPath, []byte(builder.String()), 0644)
	if err != nil {
		fmt.Println("[ERR  ] write main.cpp failed:", err)
		return err
	}

	fmt.Println("[OK   ] main.cpp generated")
	return nil
}

func extractPrototypes(ino string) string {
	fmt.Println("[STAGE] extract prototypes")

	lines := strings.Split(ino, "\n")
	var protos []string

	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "void ") && strings.Contains(line, "(") {
			if idx := strings.Index(line, "{"); idx != -1 {
				line = line[:idx]
			}
			if !strings.HasSuffix(line, ";") {
				line += ";"
			}
			protos = append(protos, line)
		}
	}

	fmt.Println("[INFO ] prototypes found =", len(protos))
	return strings.Join(protos, "\n")
}
