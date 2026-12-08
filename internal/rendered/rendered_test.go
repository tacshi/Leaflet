package rendered

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"reflect"
	"regexp"
	"strings"
	"testing"

	xhtml "golang.org/x/net/html"

	"leaflet/internal/doc"
)

func TestPagesLayOutAtTheViewsWidth(t *testing.T) {
	for name, page := range map[string]string{
		"embed":   EmbedPage("e", "<p>Hello</p>", "#fff", false, false),
		"video":   VideoPage(doc.Video{Provider: "youtube", ID: "dQw4w9WgXcQ"}),
		"diagram": DiagramPage("graph TD; A-->B", "#fff", false),
	} {
		if !strings.Contains(page, `<meta name="viewport" content="width=device-width">`) {
			t.Errorf("the %s page has no viewport", name)
		}
	}
}

func TestRenderedPagesRunOnlyTheirScripts(t *testing.T) {
	script := regexp.MustCompile(`(?s)<script([^>]*)>(.*?)</script>`)
	policy := regexp.MustCompile(`<meta http-equiv="Content-Security-Policy" content="([^"]*)">`)
	evil := `</script><script>fetch("https://evil.test")</script><img src=x onerror=alert(1)>`
	for name, page := range map[string]string{
		"diagram": DiagramPage("graph TD; A[\""+evil+"\"]-->B", "#fff", true),
	} {
		m := policy.FindStringSubmatch(page)
		if m == nil {
			t.Fatalf("the %s page has no policy", name)
		}
		csp := m[1]
		_, scripts, _ := strings.Cut(csp, "script-src")
		if scripts, _, _ = strings.Cut(scripts, ";"); !strings.HasPrefix(csp, "default-src 'none'; ") || strings.Contains(scripts, "unsafe") {
			t.Errorf("the %s page's policy is %q", name, csp)
		}
		runs := 0
		for _, s := range script.FindAllStringSubmatch(page, -1) {
			if strings.Contains(s[1], "application/json") {
				if strings.Contains(s[2], "</") {
					t.Errorf("the %s page's data ends its element: %q", name, s[2])
				}
				continue
			}
			runs++
			sum := sha256.Sum256([]byte(s[2]))
			if !strings.Contains(csp, "'sha256-"+base64.StdEncoding.EncodeToString(sum[:])+"'") {
				t.Errorf("the %s page's policy does not let its script %.40q run", name, s[2])
			}
		}
		if runs == 0 || strings.Count(csp, "'sha256-") != runs {
			t.Errorf("the %s page runs %d scripts, its policy names %d", name, runs, strings.Count(csp, "'sha256-"))
		}
	}
}

func TestEmbedPagePassesTheWheelWithItsID(t *testing.T) {
	page := EmbedPage("b1", "<p>x</p>", "#fff", false, true)
	if !strings.Contains(page, `window.mygo.call("Embeds.Scroll", id, e.data.leafletWheel)`) {
		t.Errorf("the wrapper passes the wheel without its embed: %s", page)
	}
}

func TestNoRTCGuardsFramesReached(t *testing.T) {
	if EmbedNoRTC != "<script>"+NoRTC+"</script>" || !strings.HasPrefix(EmbedFrame("<p>x</p>", "light", false), `<meta http-equiv="Content-Security-Policy" content="`+EmbedCSP+`">`+EmbedNoRTC) {
		t.Error("the embed's frame does not start without WebRTC")
	}
	for _, want := range []string{
		"RTCPeerConnection", "contentWindow", "contentDocument", "HTMLIFrameElement", "configurable: false",
		"insertNode", "surroundContents", "w.Range", "moveBefore", "w.DocumentFragment", "w.DocumentType",
	} {
		if !strings.Contains(NoRTC, want) {
			t.Errorf("NoRTC lacks %s", want)
		}
	}
}

func TestFilePlayerPage(t *testing.T) {
	audio := FilePlayerPage(false, 83)
	if !strings.Contains(audio, `<audio src="media#t=83" controls autoplay`) {
		t.Errorf("audio: %s", audio)
	}
	if video := FilePlayerPage(true, 0); !strings.Contains(video, `<video src="media" controls`) {
		t.Errorf("video: %s", video)
	}
	if !strings.Contains(VideoSeek(doc.Video{Provider: "file"}, 5), `"iframe, video, audio"`) {
		t.Error("a seek misses an audio bar")
	}
	if strings.Contains(FilePlayerCSP, "script-src") || !strings.Contains(FilePlayerCSP, "media-src 'self'") ||
		!strings.Contains(FilePlayerCSP, "img-src 'self'") {
		t.Errorf("policy %s", FilePlayerCSP)
	}
}

func TestFileMetadata(t *testing.T) {
	got := FileMetadata(`Mum's "talk"</script>`)
	if !strings.Contains(got, `"Mum's \"talk\"\u003c/script\u003e"`) || !strings.Contains(got, `{src: "cover"}`) {
		t.Errorf("metadata %s", got)
	}
}

func TestFilePlaying(t *testing.T) {
	if got := FilePlaying(true); !strings.Contains(got, "el.play()") {
		t.Errorf("play %s", got)
	}
	if got := FilePlaying(false); !strings.Contains(got, "el.pause()") {
		t.Errorf("pause %s", got)
	}
}

func TestFileSpeed(t *testing.T) {
	got := FileSpeed(1.5)
	if !strings.Contains(got, "el.defaultPlaybackRate = 1.50") || !strings.Contains(got, "el.playbackRate = 1.50") {
		t.Errorf("speed %s", got)
	}
}

func TestFileSeekTo(t *testing.T) {
	if got := FileSeekTo(83.5); !strings.Contains(got, "el.currentTime = 83.500") || strings.Contains(got, "play") {
		t.Errorf("seek %s", got)
	}
	if got := FileSeekTo(-1); !strings.Contains(got, "el.currentTime = 0.000") {
		t.Errorf("seek %s", got)
	}
}

func TestLeadSrcdocsLeadsFramesWrittenInThePage(t *testing.T) {
	plain := "<p>no frames</p><script>x = 1 < 2</script>"
	if got := LeadSrcdocs(plain); got != plain {
		t.Errorf("a page without frames changed: %s", got)
	}
	src := `<iframe SRCDOC="<iframe srcdoc='<script>b()</script>'></iframe><script>a()</script>"></iframe>` +
		`<svg><style><p></p><iframe srcdoc="<script>c()</script>"></iframe></style></svg>`
	root, err := xhtml.Parse(strings.NewReader(LeadSrcdocs(src)))
	if err != nil {
		t.Fatal(err)
	}
	var docs []string
	var walk func(n *xhtml.Node)
	walk = func(n *xhtml.Node) {
		for _, a := range n.Attr {
			if a.Key == "srcdoc" {
				docs = append(docs, a.Val)
				inner, err := xhtml.Parse(strings.NewReader(a.Val))
				if err != nil {
					t.Fatal(err)
				}
				walk(inner)
			}
		}
		for c := range n.ChildNodes() {
			walk(c)
		}
	}
	walk(root)
	if len(docs) != 3 {
		t.Fatalf("%d frames found: %q", len(docs), docs)
	}
	for _, d := range docs {
		if !strings.HasPrefix(d, EmbedNoRTCNested) {
			t.Errorf("a frame starts without NoRTC: %.80s", d)
		}
	}
}

func TestNoRTCNestedLeadsFramesTheEmbedMakes(t *testing.T) {
	for _, want := range []string{NoRTC, `createPolicy("default"`, "srcdoc", `"defaultPolicy"`, "XSLTProcessor", `"document write"`, `"appendChild"`, "guardFrames"} {
		if !strings.Contains(NoRTCNested, want) {
			t.Errorf("NoRTCNested lacks %s", want)
		}
	}
	if strings.Contains(NoRTCNested, "</script>") {
		t.Error("NoRTCNested ends the script that holds it")
	}
	if !strings.Contains(NestedCSP, "require-trusted-types-for 'script'") || !strings.Contains(NestedCSP, "trusted-types default") || strings.Contains(NestedCSP, "allow-duplicates") {
		t.Errorf("NestedCSP lets HTML past the default policy: %s", NestedCSP)
	}
}

func TestLeadWithHandlesQuotedDoctype(t *testing.T) {
	evil := `<!DOCTYPE html SYSTEM '><img/>'><script>new RTCPeerConnection()</script>`
	got := EmbedFrame(evil, "light", false)
	root, err := xhtml.Parse(strings.NewReader(got))
	if err != nil {
		t.Fatal(err)
	}
	var sawMeta, sawNoRTC bool
	var walk func(*xhtml.Node)
	walk = func(n *xhtml.Node) {
		if n.Type == xhtml.ElementNode && n.Data == "meta" {
			for _, a := range n.Attr {
				if a.Key == "http-equiv" && strings.EqualFold(a.Val, "Content-Security-Policy") {
					sawMeta = true
				}
			}
		}
		if n.Type == xhtml.ElementNode && n.Data == "script" && n.FirstChild != nil {
			if strings.Contains(n.FirstChild.Data, "RTCPeerConnection") && !sawNoRTC {
				if strings.Contains(n.FirstChild.Data, "guardFrames") {
					sawNoRTC = true
				} else {
					t.Fatalf("attacker script ran before NoRTC: %s", n.FirstChild.Data)
				}
			}
		}
		for c := range n.ChildNodes() {
			walk(c)
		}
	}
	walk(root)
	if !sawMeta || !sawNoRTC {
		t.Fatalf("quoted doctype swallowed head: meta=%v noRTC=%v\n%s", sawMeta, sawNoRTC, got)
	}
	// Unterminated quoted doctype drops trailing payload rather than swallowing head.
	unterm := `<!DOCTYPE html SYSTEM '><script>evil()</script>`
	gotUnterm := LeadWith("<script>guard()</script>", unterm)
	if strings.Contains(gotUnterm, "evil()") || !strings.Contains(gotUnterm, "<script>guard()</script>") {
		t.Errorf("unterminated doctype: %q", gotUnterm)
	}
}

func TestScriptDataEndsNoScript(t *testing.T) {
	evil := "</script><script>alert(1)</script> <!--"
	s := ScriptString(evil)
	data := dataScript("d", map[string]any{"name": evil})
	body := strings.TrimSuffix(strings.TrimPrefix(data, `<script type="application/json" id="d">`), "</script>")
	for _, out := range []string{s, body} {
		if strings.Contains(out, "</") || strings.Contains(out, "<!--") || strings.Contains(out, " ") {
			t.Errorf("%q could end its script", out)
		}
	}
	var back string
	if err := json.Unmarshal([]byte(s), &back); err != nil || back != evil {
		t.Errorf("read back as %q, %v", back, err)
	}
}

func TestModuleExports(t *testing.T) {
	code, exports := moduleExports("const a=1,b=2;export{a as render,b};\n")
	if code != "const a=1,b=2;" || !reflect.DeepEqual(exports, []export{{name: "render", local: "a"}, {name: "b", local: "b"}}) {
		t.Errorf("%q, %+v", code, exports)
	}
	if code, exports := moduleExports("const a=1;"); code != "const a=1;" || exports != nil {
		t.Errorf("a script that exports nothing: %q, %+v", code, exports)
	}
}
