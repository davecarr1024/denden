package show

// Tab is a page that every page links to.
type Tab struct{ Name, Path, Title string }

// Tabs are in the order in which pages show them.
var Tabs = []Tab{
	{"overview", "/overview", "Overview"},
	{"for-you", "/for-you", "For you"},
	{"world", "/world", "World"},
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
