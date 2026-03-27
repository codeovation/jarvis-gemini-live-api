package main

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

var (
	mu          sync.Mutex
	currentMode string = "1" // Default to Voice Only
)

func showMenu() {
	fmt.Println("\n======================================")
	fmt.Println("🤖 JARVIS COMMAND CENTER")
	fmt.Println("======================================")
	fmt.Println("1. Voice Only")
	fmt.Println("2. Voice + Webcam (iPhone/USB)")
	fmt.Println("3. Voice + Screen Share")
	fmt.Println("q. Quit Program")
	fmt.Print("Select Mode: ")
}

func main() {
	apiKey := os.Getenv("GEMINI_API_KEY")
	if apiKey == "" {
		log.Fatal("Please set the GEMINI_API_KEY environment variable.")
	}

	// 1. Connect to Gemini Live API
	u := url.URL{
		Scheme:   "wss",
		Host:     "generativelanguage.googleapis.com",
		Path:     "/ws/google.ai.generativelanguage.v1alpha.GenerativeService.BidiGenerateContent",
		RawQuery: "key=" + apiKey,
	}

	c, _, err := websocket.DefaultDialer.Dial(u.String(), nil)
	if err != nil {
		log.Fatal("Dial error:", err)
	}
	defer c.Close()

	// 2. Initial Setup Message
	setupMessage := map[string]any{
		"setup": map[string]any{
			"model": "models/gemini-3.1-flash-live-preview",
			"generationConfig": map[string]any{
				"responseModalities": []string{"AUDIO"},
				"speechConfig": map[string]any{
					"voiceConfig": map[string]any{
						"prebuiltVoiceConfig": map[string]any{"voiceName": "Charon"},
						// Other voice profiles: "Puck", "Kore", "Gacrux", "Orus", "Iapetus", "Erinome", "Schedar", "Sadaltager"
					},
				},
			},
			"systemInstruction": map[string]any{
				"parts": []map[string]any{
					{"text": "You are Jarvis, a highly efficient, polite AI assistant for a developer. Always keep your responses incredibly concise and direct. If the user shares video or screen, describe what you see accurately."},
				},
			},
		},
	}

	mu.Lock()
	c.WriteJSON(setupMessage)
	mu.Unlock()
	log.Println("✅ Jarvis Online.")

	// 3. Start Background Services
	go handleIncomingMessages(c)
	go streamMicrophone(c)
	go streamVision(c)

	// 4. Main UI Loop
	reader := bufio.NewReader(os.Stdin)
	showMenu()

	for {
		input, _ := reader.ReadString('\n')
		cmd := strings.ToLower(strings.TrimSpace(input))

		if cmd == "q" {
			fmt.Println("Shutting down Jarvis...")
			return
		}

		mu.Lock()
		switch cmd {
		case "1", "2", "3":
			currentMode = cmd
			fmt.Printf("\n🚀 Switched to Mode %s. 🎤 Jarvis is listening... Speak now!\n", cmd)
			fmt.Println("(Type 'm' for Menu or 'q' to Quit)")
		case "m":
			mu.Unlock()
			showMenu()
			mu.Lock()
		default:
			fmt.Println("⚠️ Invalid input. Type 1, 2, 3, m, or q.")
		}
		mu.Unlock()
	}
}

func handleIncomingMessages(c *websocket.Conn) {
	playCmd := exec.Command("aplay", "-c", "1", "-f", "S16_LE", "-r", "24000", "-q")
	playStdin, _ := playCmd.StdinPipe()
	playCmd.Start()

	for {
		_, message, err := c.ReadMessage()
		if err != nil {
			return
		}
		var response map[string]any
		json.Unmarshal(message, &response)

		if serverContent, exists := response["serverContent"]; exists {
			sc := serverContent.(map[string]any)
			if modelTurn, ok := sc["modelTurn"].(map[string]any); ok {
				parts := modelTurn["parts"].([]any)
				for _, part := range parts {
					p := part.(map[string]any)
					if inlineData, ok := p["inlineData"].(map[string]any); ok {
						audioBytes, _ := base64.StdEncoding.DecodeString(inlineData["data"].(string))
						playStdin.Write(audioBytes)
					}
				}
			}
		}
	}
}

func streamMicrophone(c *websocket.Conn) {
	cmd := exec.Command("arecord", "-c", "1", "-f", "S16_LE", "-r", "16000", "-t", "raw", "-q")
	stdout, _ := cmd.StdoutPipe()
	cmd.Start()

	buf := make([]byte, 2048)
	for {
		n, err := stdout.Read(buf)
		if err != nil || n == 0 {
			continue
		}

		base64Audio := base64.StdEncoding.EncodeToString(buf[:n])
		payload := map[string]any{
			"realtimeInput": map[string]any{
				"audio": map[string]any{
					"mimeType": "audio/pcm;rate=16000",
					"data":     base64Audio,
				},
			},
		}

		mu.Lock()
		c.WriteJSON(payload)
		mu.Unlock()
	}
}

func streamVision(c *websocket.Conn) {
	ticker := time.NewTicker(1 * time.Second)
	for range ticker.C {
		mu.Lock()
		mode := currentMode
		mu.Unlock()

		if mode == "1" {
			continue // Skip vision if in voice-only mode
		}

		var base64Image string
		if mode == "2" {
			// Webcam Capture
			camCmd := exec.Command("ffmpeg", "-y", "-f", "video4linux2", "-i", "/dev/video0", "-vframes", "1", "-q:v", "2", "-f", "image2", "-")
			var out bytes.Buffer
			camCmd.Stdout = &out
			if err := camCmd.Run(); err == nil {
				base64Image = base64.StdEncoding.EncodeToString(out.Bytes())
			}
		} else if mode == "3" {
			// Screen Capture (Adjust resolution/offset as needed)
			// Change resolution values to match the exact resolution of your screen
			screenCmd := exec.Command("ffmpeg", "-f", "x11grab", "-video_size", "1920x1080", "-i", ":0.0+1920,0", "-vframes", "1", "-q:v", "2", "-f", "image2", "-") // Secondary screen
			// screenCmd := exec.Command("ffmpeg", "-f", "x11grab", "-video_size", "1920x1080", "-i", ":0.0", "-vframes", "1", "-q:v", "2", "-f", "image2", "-") // Primary screen
			// screenCmd := exec.Command("ffmpeg", "-f", "x11grab", "-video_size", "3840x1080", "-i", ":0.0", "-vframes", "1", "-q:v", "2", "-f", "image2", "-") // Both screens

			var out bytes.Buffer
			screenCmd.Stdout = &out
			if err := screenCmd.Run(); err == nil {
				base64Image = base64.StdEncoding.EncodeToString(out.Bytes())
			}
		}

		if base64Image != "" {
			payload := map[string]any{
				"realtimeInput": map[string]any{
					"video": map[string]any{
						"mimeType": "image/jpeg",
						"data":     base64Image,
					},
				},
			}
			mu.Lock()
			c.WriteJSON(payload)
			mu.Unlock()
		}
	}
}
