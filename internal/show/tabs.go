package show

import "context"

// Needs is what needs the owner, as the bar of a narrow window shows it.
type Needs struct {
	// Questions counts what waits for a person, and Cases the open cases of Trouble.
	Questions, Cases int
	// QuestionsUnknown and CasesUnknown say that it could not be told.
	QuestionsUnknown, CasesUnknown bool
	// CasesStale says that the counted cases may be out of date.
	CasesStale bool
}

// ReadNeeds reads them, within a short time.
type ReadNeeds func(context.Context) Needs

// Now reads what needs the owner, or returns nil if there is no way to.
func (read ReadNeeds) Now(ctx context.Context) *Needs {
	if read == nil {
		return nil
	}
	needs := read(ctx)
	return &needs
}

// Header is what the top of a page shows.
type Header struct {
	// Tab is the name of the tab to mark, or "", and Here what a narrow window
	// calls the page.
	Tab, Here string
	// Live says that the page is kept current, with the time of its reading, which
	// ReadAt has if it is known.
	Live             bool
	Instance, ReadAt string
	Needs            *Needs
	// RequestKey is the key of the form of a request, or "" if none can be taken.
	RequestKey string
}

// HeaderTemplate defines "header", the top of every page, given a Header. It needs
// what TabsTemplate needs, the template "request-box", and the function "text".
//
// A wide window shows the name, the tabs, and the box. A narrow or low one shows a
// bar, in which the tabs and the box are panels of the browser. The style sheet
// tells which, and static/bar.js does what that cannot.
//
// After the header of every page but the one that stops Denden comes the control in
// the corner, which says whether Denden works. As written here it is a link to that
// page. A page that is kept current may ask, so it also gets the button and the
// panel that static/bar.js puts to use. Its links end in "#den", so that
// a[href="/stop"] finds only what led to that page before: a test that follows it
// waits until all that it finds can be seen, which a link in a closed panel cannot.
const HeaderTemplate = `{{define "header"}}<header>
<a class="name" href="/" aria-label="Denden world{{with .Instance}} · {{text .}}{{end}}">
{{template "logo"}}
denden{{with .Instance}} <strong>{{text .}}</strong>{{end}}</a>
<span class="here">{{.Here}}</span>
<span id="needs">{{with .Needs}}{{if .QuestionsUnknown}}<a class="tool" href="/for-you"><span aria-hidden="true">◆?</span><span class="word">Questions for you: not known</span></a>{{else if .Questions}}<a class="tool waits" href="/for-you"><span aria-hidden="true">◆</span>{{.Questions}}<span class="word"> waiting for you</span></a>{{end}}{{if .CasesUnknown}}<a class="tool" href="/trouble"><span aria-hidden="true">!?</span><span class="word">Trouble: not known</span></a>{{else if .Cases}}<a class="tool wrong" href="/trouble"><span aria-hidden="true">!</span>{{.Cases}}{{if .CasesStale}}<span aria-hidden="true">?</span>{{end}}<span class="word"> open in Trouble{{if .CasesStale}}, which may be out of date{{end}}</span></a>{{end}}{{end}}</span>
<div id="menu" popover>{{template "tabs" .Tab}}
{{if .Live}}<p id="read">{{with .ReadAt}}as of <time datetime="{{.}}">{{.}}</time>{{end}}</p>{{end}}
{{with .Instance}}<p class="instance">{{text .}}</p>{{end}}</div>
{{if .Live}}<p id="old" role="status">Not live: this page is not being refreshed.</p>{{end}}
<button class="tool" type="button" popovertarget="menu"><span aria-hidden="true">☰</span><span class="word">Menu</span></button>
<button class="tool" type="button" popovertarget="request"><span aria-hidden="true">✎</span><span class="word">Request</span><span class="some"><span aria-hidden="true">●</span><span class="word">, with text not sent</span></span></button>
{{with .RequestKey}}{{template "request-box" .}}{{end}}</header>{{if ne .Tab "stop"}}
<div id="den" data-state="unknown">
<a class="den-control" href="/stop#den"><span aria-hidden="true">?</span><span class="word">Denden: </span><span class="den-word">Not known</span></a>
{{if .Live}}<button class="den-control" type="button" popovertarget="den-stop" hidden><span aria-hidden="true">▶</span><span class="word">Denden: </span><span class="den-word">Working</span></button>
<div id="den-stop" popover role="dialog" aria-labelledby="den-ask">
<p id="den-ask"><strong>Stop Denden?</strong></p>
<p>No new work starts. What runs goes on to its end, and a landing already past its last check still finishes. Only the owner can start it again, with their passkey.</p>
<form method="post" action="/stop"><button name="to" value="stop">Stop</button><button type="button" popovertarget="den-stop" popovertargetaction="hide" autofocus>Keep working</button></form>
<p><a href="/stop#den">The page Stop</a></p>
</div>{{end}}
</div>{{end}}{{end}}`

// Tab is a page that every page links to.
type Tab struct{ Name, Path, Title string }

// Tabs are in the order in which pages show them.
var Tabs = []Tab{
	{"overview", "/overview", "Overview"},
	{"for-you", "/for-you", "For you"},
	{"world", "/world", "World"},
	{"bootstrap", "/bootstrap", "Bootstrap"},
	{"changes", "/changes", "Changes"},
	{"tasks", "/tasks", "Tasks"},
	{"execution", "/execution", "Execution"},
	{"knowledge", "/knowledge", "Knowledge"},
	{"views", "/views", "Views"},
	{"stop", "/stop", "Stop"},
	{"trouble", "/trouble", "Trouble"},
}

// TabsTemplate defines "tabs", the links to them, for a template that has their list as
// the function "tabs" and is given the name of the page that shows them, or "". It also
// defines "logo", which stands before the name of Denden.
const TabsTemplate = `{{define "tabs"}}<nav aria-label="Denden">{{$name := .}}{{range tabs}}<a href="{{.Path}}"{{if eq .Name $name}} aria-current="page"{{end}}>{{.Title}}</a>{{end}}</nav>{{end}}
{{define "logo"}}<svg viewBox="0 0 36 36" width="36" height="36" aria-hidden="true">
  <rect width="36" height="36" rx="10" fill="currentColor"/>
  <g fill="#fff5df">
    <circle cx="9" cy="11" r="4"/><circle cx="27" cy="11" r="4"/>
    <path d="M6 21a12 12 0 1 1 24 0v2c0 8-24 8-24 0Z"/>
  </g>
  <g fill="currentColor">
    <circle cx="12.5" cy="18" r="1.6"/><circle cx="23.5" cy="18" r="1.6"/>
    <path d="M15 21q3-1.5 6 0c0 4-6 4-6 0Z"/>
  </g>
</svg>{{end}}`
