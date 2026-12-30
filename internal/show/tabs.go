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
// the function "tabs" and is given the name of the page that shows them, or "".
const TabsTemplate = `{{define "tabs"}}<nav aria-label="Denden">{{$name := .}}{{range tabs}}<a href="{{.Path}}"{{if eq .Name $name}} aria-current="page"{{end}}>{{.Title}}</a>{{end}}</nav>{{end}}`
