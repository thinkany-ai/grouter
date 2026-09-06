package relay

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/input"
	"github.com/go-rod/rod/lib/proto"
	"github.com/grouter/grouter/model"
)

const maxBrowserScreenshotBytes = 12 << 20

var browserRefPattern = regexp.MustCompile(`^e[1-9][0-9]*$`)

type cloudBrowserRuntime struct {
	mu      sync.Mutex
	browser *rod.Browser
	page    *rod.Page
	cancel  context.CancelFunc
}

var cloudBrowserRuntimes = struct {
	sync.Mutex
	items map[string]*cloudBrowserRuntime
}{items: map[string]*cloudBrowserRuntime{}}

type BrowserElement struct {
	Ref      string         `json:"ref"`
	Tag      string         `json:"tag"`
	Role     string         `json:"role,omitempty"`
	Name     string         `json:"name,omitempty"`
	Type     string         `json:"type,omitempty"`
	Href     string         `json:"href,omitempty"`
	Value    string         `json:"value,omitempty"`
	Disabled bool           `json:"disabled,omitempty"`
	Box      map[string]int `json:"box,omitempty"`
}

type BrowserObservation struct {
	URL      string           `json:"url"`
	Title    string           `json:"title"`
	Text     string           `json:"text,omitempty"`
	Elements []BrowserElement `json:"elements"`
}

type BrowserAction struct {
	Action    string
	Ref       string
	Text      string
	Key       string
	Value     string
	Clear     bool
	DeltaX    float64
	DeltaY    float64
	TimeoutMS int
}

func connectCloudBrowser(connectURL string) (*cloudBrowserRuntime, error) {
	if strings.TrimSpace(connectURL) == "" {
		return nil, fmt.Errorf("cloud browser provider returned no CDP connection URL")
	}
	connectionContext, cancel := context.WithCancel(context.Background())
	browser := rod.New().Context(connectionContext).ControlURL(connectURL)
	if err := browser.Connect(); err != nil {
		cancel()
		return nil, fmt.Errorf("connect to cloud browser: %w", err)
	}
	pages, err := browser.Pages()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("list cloud browser pages: %w", err)
	}
	var page *rod.Page
	if len(pages) > 0 {
		page = pages[0]
	} else {
		page, err = browser.Page(proto.TargetCreateTarget{URL: "about:blank"})
		if err != nil {
			cancel()
			return nil, fmt.Errorf("create cloud browser page: %w", err)
		}
	}
	return &cloudBrowserRuntime{browser: browser, page: page, cancel: cancel}, nil
}

func rememberCloudBrowserRuntime(sessionID string, runtime *cloudBrowserRuntime, expiresAt time.Time) {
	cloudBrowserRuntimes.Lock()
	previous := cloudBrowserRuntimes.items[sessionID]
	cloudBrowserRuntimes.items[sessionID] = runtime
	cloudBrowserRuntimes.Unlock()
	if previous != nil && previous != runtime {
		previous.cancel()
	}
	scheduleCloudBrowserRuntimeExpiry(sessionID, runtime, expiresAt)
}

func acquireCloudBrowserRuntime(ctx context.Context, session *model.BrowserSession) (*cloudBrowserRuntime, error) {
	cloudBrowserRuntimes.Lock()
	runtime := cloudBrowserRuntimes.items[session.ID]
	cloudBrowserRuntimes.Unlock()
	if runtime != nil {
		return runtime, nil
	}

	atomic, err := model.GetProviderModelByID(session.ProviderModelID)
	if err != nil {
		return nil, fmt.Errorf("load browser provider model: %w", err)
	}
	if atomic.Provider.ID != session.ProviderID || atomic.Provider.Status != 1 {
		return nil, fmt.Errorf("browser session provider is no longer available")
	}
	provider, ok := GetProvider(&atomic.Provider).(CloudBrowserProvider)
	if !ok {
		return nil, fmt.Errorf("provider %s does not support cloud browser sessions", atomic.Provider.Name)
	}
	upstream, err := provider.GetBrowserSession(ctx, &atomic.Provider, session.UpstreamSessionID)
	if err != nil {
		return nil, fmt.Errorf("recover cloud browser session: %w", err)
	}
	if upstream.Status == "COMPLETED" || upstream.Status == "TIMED_OUT" || upstream.Status == "ERROR" {
		return nil, fmt.Errorf("cloud browser session is no longer active (status %s)", upstream.Status)
	}
	created, err := connectCloudBrowser(upstream.ConnectURL)
	if err != nil {
		return nil, err
	}

	// A second request may have reconnected the same session while this one
	// was waiting on the provider. Keep one shared CDP connection.
	cloudBrowserRuntimes.Lock()
	if existing := cloudBrowserRuntimes.items[session.ID]; existing != nil {
		cloudBrowserRuntimes.Unlock()
		created.cancel()
		return existing, nil
	}
	cloudBrowserRuntimes.items[session.ID] = created
	cloudBrowserRuntimes.Unlock()
	scheduleCloudBrowserRuntimeExpiry(session.ID, created, session.ExpiresAt)
	return created, nil
}

func scheduleCloudBrowserRuntimeExpiry(sessionID string, runtime *cloudBrowserRuntime, expiresAt time.Time) {
	if expiresAt.IsZero() {
		return
	}
	delay := time.Until(expiresAt)
	if delay < 0 {
		delay = 0
	}
	go func() {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		<-timer.C
		cloudBrowserRuntimes.Lock()
		if cloudBrowserRuntimes.items[sessionID] == runtime {
			delete(cloudBrowserRuntimes.items, sessionID)
			cloudBrowserRuntimes.Unlock()
			runtime.cancel()
			return
		}
		cloudBrowserRuntimes.Unlock()
	}()
}

func forgetCloudBrowserRuntime(sessionID string) {
	cloudBrowserRuntimes.Lock()
	runtime := cloudBrowserRuntimes.items[sessionID]
	delete(cloudBrowserRuntimes.items, sessionID)
	cloudBrowserRuntimes.Unlock()
	if runtime != nil {
		// Cancelling only disconnects gRouter's CDP websocket. Browserbase owns
		// the browser process and is released separately through its cloud API.
		runtime.cancel()
	}
}

func (r *cloudBrowserRuntime) currentPage() (*rod.Page, error) {
	if r.page != nil {
		if _, err := r.page.Info(); err == nil {
			return r.page, nil
		}
	}
	pages, err := r.browser.Pages()
	if err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("cloud browser has no open page")
	}
	r.page = pages[len(pages)-1]
	return r.page, nil
}

func (r *cloudBrowserRuntime) preferNewestPage() {
	pages, err := r.browser.Pages()
	if err == nil && len(pages) > 0 {
		r.page = pages[len(pages)-1]
	}
}

func (r *cloudBrowserRuntime) navigate(ctx context.Context, targetURL, waitUntil string, timeout time.Duration) (*BrowserObservation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page, err := r.currentPage()
	if err != nil {
		return nil, err
	}
	page = page.Context(ctx).Timeout(timeout)
	if err := page.Navigate(targetURL); err != nil {
		return nil, err
	}
	if waitUntil == "networkidle" {
		if err := page.WaitLoad(); err != nil {
			return nil, err
		}
		if err := page.WaitDOMStable(300*time.Millisecond, 0.05); err != nil {
			return nil, err
		}
	} else if err := page.WaitLoad(); err != nil {
		return nil, err
	}
	return pageMetadata(page)
}

func (r *cloudBrowserRuntime) observe(ctx context.Context, maxElements, maxTextCharacters int, timeout time.Duration) (*BrowserObservation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page, err := r.currentPage()
	if err != nil {
		return nil, err
	}
	page = page.Context(ctx).Timeout(timeout)
	object, err := page.Eval(browserObserveScript, maxElements, maxTextCharacters)
	if err != nil {
		return nil, err
	}
	var result BrowserObservation
	if err := object.Value.Unmarshal(&result); err != nil {
		return nil, fmt.Errorf("decode browser observation: %w", err)
	}
	if result.Elements == nil {
		result.Elements = []BrowserElement{}
	}
	return &result, nil
}

func (r *cloudBrowserRuntime) act(ctx context.Context, action BrowserAction, timeout time.Duration) (*BrowserObservation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page, err := r.currentPage()
	if err != nil {
		return nil, err
	}
	page = page.Context(ctx).Timeout(timeout)
	var element *rod.Element
	if action.Ref != "" {
		if !browserRefPattern.MatchString(action.Ref) {
			return nil, fmt.Errorf("invalid element ref %q", action.Ref)
		}
		element, err = page.Element(`[data-grouter-ref="` + action.Ref + `"]`)
		if err != nil {
			return nil, fmt.Errorf("element %s is no longer available; call browser_observe again", action.Ref)
		}
	}

	switch action.Action {
	case "click":
		if element == nil {
			return nil, fmt.Errorf("ref is required for click")
		}
		err = element.Click(proto.InputMouseButtonLeft, 1)
	case "type":
		if element == nil {
			return nil, fmt.Errorf("ref is required for type")
		}
		if action.Clear {
			if err = element.SelectAllText(); err == nil {
				err = element.Input("")
			}
		}
		if err == nil {
			err = element.Input(action.Text)
		}
	case "press":
		if element != nil {
			err = element.Focus()
		}
		if err == nil {
			key, ok := browserKey(action.Key)
			if !ok {
				return nil, fmt.Errorf("unsupported key %q", action.Key)
			}
			err = page.Keyboard.Press(key)
		}
	case "select":
		if element == nil {
			return nil, fmt.Errorf("ref is required for select")
		}
		object, evalErr := page.Eval(`(ref, value) => {
          const el = document.querySelector('[data-grouter-ref="' + ref + '"]');
          if (!(el instanceof HTMLSelectElement)) throw new Error('element is not a select');
          const option = Array.from(el.options).find(o => o.value === value || o.text === value);
          if (!option) throw new Error('option not found');
          el.value = option.value;
          el.dispatchEvent(new Event('input', { bubbles: true }));
          el.dispatchEvent(new Event('change', { bubbles: true }));
          return true;
        }`, action.Ref, action.Value)
		_ = object
		err = evalErr
	case "scroll":
		err = page.Mouse.Scroll(action.DeltaX, action.DeltaY, 4)
	case "wait":
		wait := time.Duration(action.TimeoutMS) * time.Millisecond
		select {
		case <-ctx.Done():
			err = ctx.Err()
		case <-time.After(wait):
		}
	default:
		return nil, fmt.Errorf("unsupported browser action %q", action.Action)
	}
	if err != nil {
		return nil, err
	}

	if action.Action == "click" {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(150 * time.Millisecond):
		}
		r.preferNewestPage()
		page, err = r.currentPage()
		if err != nil {
			return nil, err
		}
		page = page.Context(ctx).Timeout(timeout)
	}
	return pageMetadata(page)
}

func (r *cloudBrowserRuntime) screenshot(ctx context.Context, fullPage bool, format string, quality *int, timeout time.Duration) ([]byte, string, *BrowserObservation, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	page, err := r.currentPage()
	if err != nil {
		return nil, "", nil, err
	}
	page = page.Context(ctx).Timeout(timeout)
	request := &proto.PageCaptureScreenshot{FromSurface: true, CaptureBeyondViewport: fullPage}
	mimeType := "image/png"
	if format == "jpeg" {
		request.Format = proto.PageCaptureScreenshotFormatJpeg
		request.Quality = quality
		mimeType = "image/jpeg"
	} else {
		request.Format = proto.PageCaptureScreenshotFormatPng
	}
	data, err := page.Screenshot(fullPage, request)
	if err != nil {
		return nil, "", nil, err
	}
	if len(data) > maxBrowserScreenshotBytes {
		return nil, "", nil, fmt.Errorf("screenshot is too large (%d bytes; maximum %d)", len(data), maxBrowserScreenshotBytes)
	}
	metadata, err := pageMetadata(page)
	return data, mimeType, metadata, err
}

func pageMetadata(page *rod.Page) (*BrowserObservation, error) {
	info, err := page.Info()
	if err != nil {
		return nil, err
	}
	return &BrowserObservation{URL: info.URL, Title: info.Title, Elements: []BrowserElement{}}, nil
}

func browserKey(name string) (input.Key, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "enter", "return":
		return input.Enter, true
	case "tab":
		return input.Tab, true
	case "escape", "esc":
		return input.Escape, true
	case "backspace":
		return input.Backspace, true
	case "delete":
		return input.Delete, true
	case "space":
		return input.Space, true
	case "arrowup", "up":
		return input.ArrowUp, true
	case "arrowdown", "down":
		return input.ArrowDown, true
	case "arrowleft", "left":
		return input.ArrowLeft, true
	case "arrowright", "right":
		return input.ArrowRight, true
	case "pageup":
		return input.PageUp, true
	case "pagedown":
		return input.PageDown, true
	case "home":
		return input.Home, true
	case "end":
		return input.End, true
	default:
		return 0, false
	}
}

const browserObserveScript = `(maxElements, maxTextCharacters) => {
  document.querySelectorAll('[data-grouter-ref]').forEach(el => el.removeAttribute('data-grouter-ref'));
  const selector = [
    'a[href]', 'button', 'input', 'textarea', 'select',
    '[role="button"]', '[role="link"]', '[role="checkbox"]', '[role="radio"]',
    '[role="textbox"]', '[contenteditable="true"]', '[tabindex]:not([tabindex="-1"])'
  ].join(',');
  const visible = el => {
    const style = getComputedStyle(el);
    const rect = el.getBoundingClientRect();
    return style.visibility !== 'hidden' && style.display !== 'none' && Number(style.opacity) !== 0 && rect.width > 0 && rect.height > 0;
  };
  const clean = value => String(value || '').replace(/\s+/g, ' ').trim().slice(0, 300);
  const elements = [];
  for (const el of document.querySelectorAll(selector)) {
    if (elements.length >= maxElements || !visible(el)) continue;
    const ref = 'e' + (elements.length + 1);
    el.setAttribute('data-grouter-ref', ref);
    const rect = el.getBoundingClientRect();
    const type = clean(el.getAttribute('type'));
    const isPassword = type.toLowerCase() === 'password';
    elements.push({
      ref,
      tag: el.tagName.toLowerCase(),
      role: clean(el.getAttribute('role')),
      name: clean(el.getAttribute('aria-label') || el.innerText || el.getAttribute('title') || el.getAttribute('placeholder') || el.getAttribute('alt')),
      type,
      href: el instanceof HTMLAnchorElement ? el.href : '',
      value: !isPassword && 'value' in el ? clean(el.value) : '',
      disabled: Boolean(el.disabled || el.getAttribute('aria-disabled') === 'true'),
      box: { x: Math.round(rect.x), y: Math.round(rect.y), width: Math.round(rect.width), height: Math.round(rect.height) }
    });
  }
  const text = document.body ? String(document.body.innerText || '').slice(0, maxTextCharacters) : '';
  return { url: location.href, title: document.title, text, elements };
}`
