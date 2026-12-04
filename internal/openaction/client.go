package openaction

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/kowalsky/opendeck-audio/internal/ws"
)

// LaunchArgs holds the CLI arguments passed by OpenDeck / Stream Deck host.
type LaunchArgs struct {
	Port          string
	PluginUUID    string
	RegisterEvent string
	Info          string
}

// ParseArgs extracts OpenAction/Stream Deck SDK arguments from os.Args[1:].
func ParseArgs(args []string) (LaunchArgs, error) {
	var parsed LaunchArgs
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-port":
			if i+1 < len(args) {
				i++
				parsed.Port = args[i]
			}
		case "-pluginUUID":
			if i+1 < len(args) {
				i++
				parsed.PluginUUID = args[i]
			}
		case "-registerEvent":
			if i+1 < len(args) {
				i++
				parsed.RegisterEvent = args[i]
			}
		case "-info":
			if i+1 < len(args) {
				i++
				parsed.Info = args[i]
			}
		}
	}
	if parsed.Port == "" || parsed.PluginUUID == "" || parsed.RegisterEvent == "" {
		return parsed, errors.New("missing required OpenAction arguments (-port, -pluginUUID, -registerEvent)")
	}
	return parsed, nil
}

// Coordinates represents a key's physical position on a Stream Deck grid.
type Coordinates struct {
	Column int `json:"column"`
	Row    int `json:"row"`
}

// IncomingEvent represents a raw event sent by the OpenDeck server.
type IncomingEvent struct {
	Event   string          `json:"event"`
	Action  string          `json:"action"`
	Context string          `json:"context"`
	Device  string          `json:"device"`
	Payload json.RawMessage `json:"payload"`
}

// KeyPayload is shared by willAppear, willDisappear, keyDown, keyUp, didReceiveSettings.
type KeyPayload struct {
	Settings         json.RawMessage `json:"settings"`
	Coordinates      *Coordinates    `json:"coordinates"`
	State            int             `json:"state"`
	UserDesiredState int             `json:"userDesiredState"`
	IsInMultiAction  bool            `json:"isInMultiAction"`
	Controller       string          `json:"controller"`
}

// GlobalSettingsPayload is received with didReceiveGlobalSettings.
type GlobalSettingsPayload struct {
	Settings json.RawMessage `json:"settings"`
}

// Client manages the OpenAction WebSocket session and caches visual state per context.
type Client struct {
	args LaunchArgs
	conn *ws.Conn

	cacheMu    sync.Mutex
	imageCache map[string]string
	titleCache map[string]string
}

// Connect establishes the WebSocket connection and registers the plugin with OpenDeck.
func Connect(args LaunchArgs) (*Client, error) {
	url := fmt.Sprintf("ws://127.0.0.1:%s", args.Port)
	conn, err := ws.Dial(url, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("connect OpenAction server: %w", err)
	}

	c := &Client{
		args:       args,
		conn:       conn,
		imageCache: make(map[string]string),
		titleCache: make(map[string]string),
	}

	if err := c.send(map[string]any{
		"event": args.RegisterEvent,
		"uuid":  args.PluginUUID,
	}); err != nil {
		conn.Close()
		return nil, fmt.Errorf("register plugin: %w", err)
	}

	// Immediately fetch global settings after registration.
	_ = c.GetGlobalSettings()
	return c, nil
}

// ReadEvent blocks until the next event arrives from OpenDeck.
func (c *Client) ReadEvent() (IncomingEvent, error) {
	raw, err := c.conn.ReadText()
	if err != nil {
		return IncomingEvent{}, err
	}
	var ev IncomingEvent
	if err := json.Unmarshal(raw, &ev); err != nil {
		return IncomingEvent{}, fmt.Errorf("unmarshal OpenAction event: %w", err)
	}
	return ev, nil
}

// Close terminates the OpenAction WebSocket connection.
func (c *Client) Close() error {
	return c.conn.Close()
}

// InvalidateContext clears cached image/title state for a key (call on willAppear / willDisappear).
func (c *Client) InvalidateContext(context string) {
	c.cacheMu.Lock()
	delete(c.imageCache, context)
	delete(c.titleCache, context)
	c.cacheMu.Unlock()
}

// SetImage sends a base64 data URI image only if it differs from the last sent image for context.
func (c *Client) SetImage(context, imageDataURI string) error {
	c.cacheMu.Lock()
	if prev, ok := c.imageCache[context]; ok && prev == imageDataURI {
		c.cacheMu.Unlock()
		return nil
	}
	c.imageCache[context] = imageDataURI
	c.cacheMu.Unlock()

	return c.send(map[string]any{
		"event":   "setImage",
		"context": context,
		"payload": map[string]any{
			"image":  imageDataURI,
			"target": 0,
		},
	})
}

// SetTitle sets the button title only if it differs from the last sent title for context.
func (c *Client) SetTitle(context, title string) error {
	c.cacheMu.Lock()
	if prev, ok := c.titleCache[context]; ok && prev == title {
		c.cacheMu.Unlock()
		return nil
	}
	c.titleCache[context] = title
	c.cacheMu.Unlock()

	return c.send(map[string]any{
		"event":   "setTitle",
		"context": context,
		"payload": map[string]any{
			"title":  title,
			"target": 0,
		},
	})
}

// SetSettings persists settings for a specific action instance.
func (c *Client) SetSettings(context string, settings any) error {
	return c.send(map[string]any{
		"event":   "setSettings",
		"context": context,
		"payload": settings,
	})
}

// GetGlobalSettings requests plugin-wide settings from OpenDeck.
func (c *Client) GetGlobalSettings() error {
	return c.send(map[string]any{
		"event":   "getGlobalSettings",
		"context": c.args.PluginUUID,
	})
}

// SetGlobalSettings persists plugin-wide settings in OpenDeck.
func (c *Client) SetGlobalSettings(settings any) error {
	return c.send(map[string]any{
		"event":   "setGlobalSettings",
		"context": c.args.PluginUUID,
		"payload": settings,
	})
}

// SendToPropertyInspector sends a custom payload to an open Property Inspector UI.
func (c *Client) SendToPropertyInspector(action, context string, payload any) error {
	return c.send(map[string]any{
		"event":   "sendToPropertyInspector",
		"action":  action,
		"context": context,
		"payload": payload,
	})
}

// ShowAlert briefly flashes a warning indicator on the hardware key.
func (c *Client) ShowAlert(context string) error {
	return c.send(map[string]any{
		"event":   "showAlert",
		"context": context,
	})
}

// ShowOk briefly flashes a success checkmark on the hardware key.
func (c *Client) ShowOk(context string) error {
	return c.send(map[string]any{
		"event":   "showOk",
		"context": context,
	})
}

// LogMessage writes a log line into OpenDeck's plugin log.
func (c *Client) LogMessage(msg string) {
	if err := c.send(map[string]any{
		"event": "logMessage",
		"payload": map[string]any{
			"message": msg,
		},
	}); err != nil {
		log.Printf("[opendeck-audio] %s", msg)
	}
}

func (c *Client) send(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.conn.WriteText(data)
}
