// Package ui is the tui-q interface: two rows of tabs, a content area, and
// a status bar, all drawn as Lip Gloss layers so the mouse can address them.
package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/lawsmd/tui-q/ext"
	"github.com/lawsmd/tui-q/internal/arrange"
	"github.com/lawsmd/tui-q/internal/attach"
	"github.com/lawsmd/tui-q/internal/browser"
	"github.com/lawsmd/tui-q/internal/checklist"
	"github.com/lawsmd/tui-q/internal/drafts"
	"github.com/lawsmd/tui-q/internal/editor"
	"github.com/lawsmd/tui-q/internal/hit"
	"github.com/lawsmd/tui-q/internal/ops"
	"github.com/lawsmd/tui-q/internal/people"
	"github.com/lawsmd/tui-q/internal/prefs"
	"github.com/lawsmd/tui-q/internal/session"
	"github.com/lawsmd/tui-q/profile"
	"github.com/lawsmd/tui-q/provider"
	"github.com/lawsmd/tui-q/ticket"
)

// Smallest pane the interface draws in.
const (
	minWidth  = 40
	minHeight = 9
)

// wheelStep is how many rows one wheel notch scrolls.
const wheelStep = 3

// Layer IDs. An ID with a colon carries an index after it.
const (
	idQueueTab  = "queue"
	idTicketTab = "tab"
	idTabClose  = "tabx"
	idRow       = "row"
	idRefresh   = "refresh"
	idQuit      = "quit"
	// idNew is the button that makes a ticket in the queue on screen.
	idNew      = "new"
	idStatus   = "status"
	idOpen     = "open"
	idCopyLink = "copylink"
	// idRowLink is the copy-link button at the left end of a table row.
	idRowLink    = "rowlink"
	idMore       = "more"
	idEdge       = "edge"
	idLeft       = "left"
	idRight      = "right"
	idLane       = "lane"
	idCard       = "card"
	idMenu       = "menu"
	idMenuItem   = "menuitem"
	idMove       = "move"
	idAssign     = "assign"
	idField      = "field"
	idForm       = "form"
	idFormCancel = "formcancel"
	// idPicker is the tag box, which is also the search for a ticket; the
	// others are a tag in it, a search result, and its buttons.
	idPicker     = "picker"
	idPickTag    = "picktag"
	idPickItem   = "pickitem"
	idPickSave   = "picksave"
	idPickClear  = "pickclear"
	idPickCancel = "pickcancel"
	idGear       = "gear"
	idAction     = "action"
	// idSection is a line of an instance's sidebar section that has actions.
	idSection  = "section"
	idJump     = "jump"
	idPagePrev = "pageprev"
	idPageNext = "pagenext"
	// idBucketInfo is the info mark on a bucket heading.
	idBucketInfo = "bucketinfo"
	// idFile is the line of an attachment in a ticket.
	idFile = "file"
	// idCommentOrder is the control that turns the order of comments round.
	idCommentOrder = "commentorder"
	// idPart is a switch between the description of a ticket and the rest
	// of it, where the description is edited in place.
	idPart = "part"
	// idCommentCopy is the copy control on the border of a comment.
	idCommentCopy = "commentcopy"
	// idComment is the line of the comment box, and the two after it are
	// the buttons on that line.
	idComment        = "comment"
	idCommentSend    = "commentsend"
	idCommentDiscard = "commentdiscard"
	// idCommentKind is one of the kinds of comment on the line of the box.
	idCommentKind = "commentkind"
	// idLink is the key of a linked ticket in the sidebar of a ticket.
	idLink = "link"
)

// hitEvent is one mouse gesture.
type hitEvent = hit.Event

func layerID(kind string, n int) string { return kind + ":" + strconv.Itoa(n) }

func splitID(id string) (kind string, n int) {
	kind, rest, ok := strings.Cut(id, ":")
	if !ok {
		return id, -1
	}
	n, err := strconv.Atoi(rest)
	if err != nil {
		return kind, -1
	}
	return kind, n
}

// queueLoadedMsg carries the result of a queue search.
type queueLoadedMsg struct {
	index, seq int
	tickets    []ticket.Ticket
	// quiet says the read followed a change made outside the interface,
	// and nobody is waiting on it.
	quiet bool
}

// bucketLoadedMsg carries one page of a bucket that has its own query.
type bucketLoadedMsg struct {
	queue, bucket, seq, page int
	result                   provider.Page
	quiet                    bool
}

// ticketLoadedMsg carries one ticket loaded in full and the moves open to
// it.
type ticketLoadedMsg struct {
	src *source
	t   ticket.Ticket
	trs []ticket.Transition
	// quiet says the read followed a change made outside the interface.
	quiet bool
}

// meMsg carries the user the credentials belong to, and labelsMsg the
// platform's names for the profile's fields.
type (
	meMsg struct {
		src *source
		me  ticket.User
	}
	labelsMsg struct {
		src    *source
		labels map[string]string
	}
)

// browserOpenedMsg reports that the browser was started.
type browserOpenedMsg struct{}

// Model is the whole application state.
type Model struct {
	// sources are the platforms the interface shows tickets from. Each
	// queue and each open ticket belongs to one of them.
	sources []*source
	styles  Styles
	// hover is the ID of the layer the mouse is over, or "" while that is
	// not shown: see under. px, py is the cell the mouse was last reported
	// at, and pointed whether it has been reported at all.
	hover   string
	px, py  int
	pointed bool
	w, h    int

	queues      []*queue
	activeQueue int
	tabs        []*ticketTab
	// activeTab is the open ticket being shown, or -1 when the queue is.
	activeTab int
	// only is the ID of the one ticket the program was started to show, or
	// empty. With it set no queue is loaded or drawn, and nothing leads
	// away from the ticket. onlySrc is the source it belongs to.
	only    string
	onlySrc *source

	ops      *ops.Runner
	mouse    hit.Tracker
	spin     spinner.Model
	spinning bool

	// menu is the open menu, form the open form, and drag the card being
	// carried. All are nil most of the time.
	menu *menu
	form *form
	// picker is the open tag box or search for a ticket, or nil.
	picker *picker
	drag   *drag
	// sel is the text being selected with the mouse, or nil.
	sel *selection
	// resize is the column edge being dragged, or nil.
	resize *resize
	// tabDrag is the ticket tab being dragged, or nil, and tabSpans where
	// the last frame drew each ticket tab.
	tabDrag  *tabDrag
	tabSpans []span
	// jump is the box on the top row that takes a ticket number, key or
	// link, and jumping says it has the keyboard.
	jump    textinput.Model
	jumping bool
	// composer is the comment box of the ticket on screen, or nil.
	// openEditor makes the box one is written in, and warm gets the editor
	// ready ahead of the first box. noEditor is why the last box did not
	// open, or empty: no other is opened until the user asks for one.
	composer *composer
	// body is the editor of the description on screen, or nil, and saves
	// holds each description touched in one as the user last had it
	// (body.go). noBody is why the last editor did not open, or empty:
	// descriptions are shown as text until the user asks for it again.
	body   *bodyBox
	saves  map[saveKey]*bodySave
	noBody string
	// retired is closed once every comment box that left the screen has
	// closed, or is nil when none has. Boxes close off the UI goroutine.
	retired    chan struct{}
	noEditor   string
	openEditor func(editor.Config) (editor.Box, error)
	warm       func()
	// openFile hands an attachment read from a ticket to the program for
	// its type.
	openFile func(path string) error
	// pics are the pictures of the ticket on screen that are drawn in its
	// view, by attachment ID, and picsOf is that ticket, of the source
	// picsSrc. openPicture makes a picture ready to draw, and noPictures
	// is why none can be, or empty.
	pics        map[string]*picture
	picsOf      string
	picsSrc     *source
	openPicture func(path, background string) (editor.Picture, error)
	noPictures  string
	// undo puts the screen back when the running write fails.
	undo func()
	// notice is a one-line message for the status bar. The next click
	// clears it.
	notice string

	// comp is the last frame drawn. Hit tests run against it, since it is
	// what the user was looking at when they clicked.
	comp *lipgloss.Compositor
	// last is the view made from comp. fresh says no message has changed
	// what is drawn since it was made, and still that the message handled
	// last was a move of the mouse that left the same control lit. With
	// both set, last is the frame to show again.
	last  tea.View
	fresh bool
	still bool
	// drawnWidth is the width a main column of a ticket was last drawn at.
	// A command that reads a ticket renders its Markdown at this width.
	drawnWidth atomic.Int64

	// session is the file that tells another process which tickets are
	// open in tabs, or nil. sessionSent is the tabs last sent to it, and
	// sessionN the number of times they have changed.
	session     *session.Writer
	sessionSent []session.Tab
	sessionN    int

	// poll is how often the sources are asked whether their tickets have
	// changed outside the interface, or zero for never.
	poll time.Duration
}

// Source is one platform the interface is started with: a profile, the
// provider that serves it, and what is kept for its site on this machine.
type Source struct {
	// Name tells the queues of this source from another's that have the
	// same name. It may be empty when the interface has one source.
	Name     string
	Profile  *profile.Profile
	Provider provider.Provider
	// Prefs holds the settings changed from inside the interface. When it
	// is nil they last until the program exits.
	Prefs *prefs.Store
	// Drafts holds the comments started and not sent. When it is nil they
	// last until the program exits.
	Drafts *drafts.Store
	// People holds the people mentioned in comments, who are offered first
	// after "@". When it is nil they last until the program exits.
	People *people.Store
	// Files keeps the attachments read from tickets. When it is nil no
	// attachment can be opened.
	Files *attach.Store
	// Actions are the instance's own actions on a ticket of this source.
	Actions []ext.Action
	// Sections are the instance's own sections at the top of the ticket
	// sidebar.
	Sections []ext.Section
	// Fields are the instance's own fields under the profile's fields in
	// the ticket sidebar.
	Fields []ext.Fields
	// Ref names a ticket of this source to another program, where its
	// key alone would not say which ticket is meant. When it is nil the
	// key is the name.
	Ref func(ticket.Ticket) string
}

// Options are the parts of the model that do not belong to one source.
type Options struct {
	// Ticket is the ID of one ticket to start on, and TicketSource the
	// place of its source among the sources. When Ticket is set the
	// interface loads no queue: it shows that ticket, and the tickets
	// opened from it or from the jump box, each in a tab.
	Ticket       string
	TicketSource int
	// OpenEditor makes the box a comment is written in. When it is nil, or
	// the provider cannot add comments, the interface offers no comment
	// box.
	OpenEditor func(editor.Config) (editor.Box, error)
	// OpenPicture makes a picture of a ticket ready to draw in the ticket
	// view. When it is nil, or the profile does not ask for pictures, a
	// picture is shown by its name only.
	OpenPicture func(path, background string) (editor.Picture, error)
	// WarmEditor, when set, is called once as the first ticket is shown,
	// to get the editor ready ahead of the first comment.
	WarmEditor func()
	// Session is told which tickets are open in tabs, for "tq tabs" to
	// print from another process. When it is nil nothing is told.
	Session *session.Writer
	// Poll is how often a provider whose tickets other programs change
	// (provider.Watcher) is asked whether they have. Zero means never.
	Poll time.Duration
}

// New builds the model for one source or more. The queues of the sources
// are its queue tabs, in the order the sources are given.
func New(sources []Source, opts Options) *Model {
	m := &Model{
		openFile:    browser.OpenFile,
		openEditor:  opts.OpenEditor,
		openPicture: opts.OpenPicture,
		warm:        opts.WarmEditor,
		session:     opts.Session,
		styles:      DefaultStyles(),
		activeTab:   -1,
		only:        opts.Ticket,
		poll:        opts.Poll,
		ops:         ops.New(),
		spin:        spinner.New(spinner.WithSpinner(spinner.MiniDot)),
	}
	m.jump = newJump(m.styles)
	for _, s := range sources {
		src := &source{
			name:     s.Name,
			prof:     s.Profile,
			prov:     s.Provider,
			prefs:    s.Prefs,
			drafts:   s.Drafts,
			people:   s.People,
			files:    s.Files,
			actions:  s.Actions,
			sections: s.Sections,
			fields:   s.Fields,
			ref:      s.Ref,
		}
		if src.prefs == nil {
			src.prefs = prefs.Open("")
		}
		if src.drafts == nil {
			src.drafts = drafts.Open("")
		}
		if src.people == nil {
			src.people = people.Open("")
		}
		if src.files == nil {
			src.files = attach.Open("")
		}
		if src.ref == nil {
			src.ref = func(t ticket.Ticket) string { return t.Key }
		}
		m.sources = append(m.sources, src)
		m.addQueues(src)
	}
	m.onlySrc = m.sources[clamp(opts.TicketSource, 0, len(m.sources)-1)]
	m.nameQueues()
	return m
}

// addQueues gives the model the queues of a source's profile.
func (m *Model) addQueues(src *source) {
	queue := func(i int) *queue {
		return &queue{src: src, cfg: &src.prof.Queues[i], loads: map[int]bool{}, newest: map[int]int{}}
	}
	before := len(m.queues)
	_, recent := src.prov.(provider.RecentReader)
	for i := range src.prof.Queues {
		// A platform that cannot read history has no recent queue.
		if src.prof.Queues[i].Recent && !recent {
			continue
		}
		q := queue(i)
		if q.cfg.Checklist() {
			q.list = &checklistView{store: checklist.Open(q.cfg.File)}
		}
		m.queues = append(m.queues, q)
	}
	if len(m.queues) == before {
		// Every queue is a recent one: show the first, which says why it
		// cannot load.
		m.queues = append(m.queues, queue(0))
	}
}

// nameQueues gives each queue the name on its tab: its own, with the name
// of its source after it where a queue of another source has the same.
func (m *Model) nameQueues() {
	for _, q := range m.queues {
		q.name = q.cfg.Name
		for _, other := range m.queues {
			if other.src != q.src && q.src.name != "" && strings.EqualFold(other.cfg.Name, q.cfg.Name) {
				q.name = q.cfg.Name + ", " + q.src.name
			}
		}
	}
}

// Init loads every queue, the user's own account, and the platform's
// names for the profile's fields. Started on one ticket, it loads that
// ticket in place of the queues.
func (m *Model) Init() tea.Cmd {
	var cmds []tea.Cmd
	for _, src := range m.sources {
		cmds = append(cmds,
			m.start("Loading the account", ops.Background, func(ctx context.Context) (tea.Msg, error) {
				me, err := src.prov.Me(ctx)
				if err != nil {
					return nil, fmt.Errorf("account: %w", err)
				}
				return meMsg{src: src, me: me}, nil
			}),
			m.start("Loading field names", ops.Background, func(ctx context.Context) (tea.Msg, error) {
				labels, err := src.prov.FieldLabels(ctx)
				if err != nil {
					return nil, fmt.Errorf("field names: %w", err)
				}
				return labelsMsg{src: src, labels: labels}, nil
			}))
	}
	cmds = append(cmds, m.pollTick())
	if m.only != "" {
		return tea.Batch(append(cmds, m.loadByID(m.onlySrc, m.only))...)
	}
	return tea.Batch(append(cmds, m.reloadQueues())...)
}

// reloadQueues loads every queue again.
func (m *Model) reloadQueues() tea.Cmd {
	cmds := make([]tea.Cmd, 0, len(m.queues))
	for i := range m.queues {
		cmds = append(cmds, m.loadQueue(i))
	}
	return tea.Batch(cmds...)
}

// reloadQueuesOf loads the queues of one source again.
func (m *Model) reloadQueuesOf(src *source) tea.Cmd {
	var cmds []tea.Cmd
	for i, q := range m.queues {
		if q.src == src {
			cmds = append(cmds, m.loadQueue(i))
		}
	}
	return tea.Batch(cmds...)
}

// start runs a provider call through the operation runner and keeps the
// status bar spinner ticking while it runs. The mode says whether input is
// refused until it ends: ops.Wait for a read the user asked for, ops.Write
// for a change, and ops.Background for anything else.
func (m *Model) start(label string, mode ops.Mode, fn ops.Func) tea.Cmd {
	return m.spinWith(m.ops.Start(label, mode, fn))
}

// spinWith adds the spinner's tick to the command of a new operation.
func (m *Model) spinWith(cmd tea.Cmd) tea.Cmd {
	if m.spinning {
		return cmd
	}
	m.spinning = true
	return tea.Batch(cmd, m.spin.Tick)
}

// loadQueue runs the query of a queue, and loads the page on screen of
// each bucket that has a query of its own.
func (m *Model) loadQueue(i int) tea.Cmd { return m.readQueue(i, false) }

// readQueue is loadQueue. A quiet read is one nobody asked for, made after
// the tickets changed outside the interface: the status bar does not name
// it, and the queue stays as it is drawn, and takes input, until the
// answer comes.
func (m *Model) readQueue(i int, quiet bool) tea.Cmd {
	q := m.queues[i]
	if q.list != nil {
		// A checklist is a file on this machine, read at once.
		m.loadChecklist(q)
		return nil
	}
	src := q.src
	if !quiet {
		q.loading = true
	}
	var cmds []tea.Cmd
	if !q.cfg.OwnQueries() {
		cfg := q.cfg
		seq := q.reading(fromQueue)
		cmds = append(cmds, m.startRead(q, quiet, "Loading "+q.cfg.Name, func(ctx context.Context) (tea.Msg, error) {
			tickets, err := arrange.Own(ctx, src.prov, cfg)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", q.cfg.Name, err)
			}
			return queueLoadedMsg{index: i, seq: seq, tickets: tickets, quiet: quiet}, nil
		}))
	}
	for j, b := range q.cfg.Buckets {
		if b.Query != "" {
			cmds = append(cmds, m.readBucket(i, j, q.page(j).page, quiet))
		}
	}
	return tea.Batch(cmds...)
}

// startRead starts a read of a queue. One that is not quiet is one the
// queue waits on: the queue refuses input until it ends.
func (m *Model) startRead(q *queue, quiet bool, label string, fn ops.Func) tea.Cmd {
	if quiet {
		return m.ops.Start(label, ops.Quiet, fn)
	}
	cmd := m.start(label, ops.Background, fn)
	q.loads[m.ops.Last()] = true
	return cmd
}

// loadBucket loads one page of a bucket that has its own query. A page
// past the first that comes back empty or is refused, as it may be after
// a change to the tickets, is answered with the first page.
func (m *Model) loadBucket(i, j, page int) tea.Cmd { return m.readBucket(i, j, page, false) }

func (m *Model) readBucket(i, j, page int, quiet bool) tea.Cmd {
	q := m.queues[i]
	src := q.src
	b := q.cfg.Buckets[j]
	st := q.page(j)
	if page < 0 || page >= len(st.cursors) {
		page = 0
	}
	cursor := ""
	label := "Loading " + b.Name
	if page > 0 {
		cursor = st.cursors[page]
		label = fmt.Sprintf("%s, page %d", label, page+1)
	}
	seq := q.reading(j)
	return m.startRead(q, quiet, label, func(ctx context.Context) (tea.Msg, error) {
		result, err := src.prov.SearchPage(ctx, b.Query, cursor, b.PageSize)
		if page > 0 && (err != nil || len(result.Tickets) == 0) {
			page = 0
			result, err = src.prov.SearchPage(ctx, b.Query, "", b.PageSize)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", b.Name, err)
		}
		return bucketLoadedMsg{queue: i, bucket: j, seq: seq, page: page, result: result, quiet: quiet}, nil
	})
}

// turnPage shows the page before or after the one a bucket is on. A
// bucket with its own query loads it; any other has its tickets already.
func (m *Model) turnPage(j, by int) tea.Cmd {
	q := m.queues[m.activeQueue]
	if j < 0 || j >= len(q.cfg.Buckets) {
		return nil
	}
	st := q.page(j)
	if q.cfg.Buckets[j].Query == "" {
		// The next draw keeps the page inside the bucket.
		st.page = max(st.page+by, 0)
		return nil
	}
	if (by > 0 && !st.more) || (by < 0 && st.page == 0) {
		return nil
	}
	return m.loadBucket(m.activeQueue, j, st.page+by)
}

// openTicket shows a ticket in a tab, adding the tab when the ticket is not
// already open, and loads the full ticket.
func (m *Model) openTicket(src *source, t ticket.Ticket) tea.Cmd {
	m.warmEditor(src)
	for i, tab := range m.tabs {
		if tab.is(src, t.ID) {
			m.activeTab = i
			return nil
		}
	}
	m.tabs = append(m.tabs, &ticketTab{src: src, t: t, loading: true})
	m.activeTab = len(m.tabs) - 1
	return m.loadTicket(src, t.ID, t.Key)
}

func (m *Model) loadTicket(src *source, id, key string) tea.Cmd {
	return m.start("Loading "+key, ops.Wait, func(ctx context.Context) (tea.Msg, error) {
		t, trs, err := m.read(src, ctx, id)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}
		return ticketLoadedMsg{src: src, t: t, trs: trs}, nil
	})
}

// read loads a ticket in full with the moves open to it, and renders its
// Markdown for the frame that will show it. It runs inside a command. A
// platform that reads the two together does so (provider.Loader). On any
// other, the moves are read after the ticket.
func (m *Model) read(src *source, ctx context.Context, id string) (ticket.Ticket, []ticket.Transition, error) {
	var (
		t   ticket.Ticket
		trs []ticket.Transition
		err error
	)
	if l, ok := src.prov.(provider.Loader); ok {
		t, trs, err = l.Load(ctx, id)
	} else if t, err = src.prov.Get(ctx, id); err == nil {
		// A ticket with no moves open is still worth showing.
		trs, _ = src.prov.Transitions(ctx, t.ID)
	}
	if err != nil {
		return ticket.Ticket{}, nil, err
	}
	m.prewarm(src, t)
	return t, trs, nil
}

func (m *Model) closeTab(i int) {
	if i < 0 || i >= len(m.tabs) || m.lastTab() {
		return
	}
	m.tabDrag = nil
	m.tabs = append(m.tabs[:i], m.tabs[i+1:]...)
	switch {
	case m.activeTab == i:
		// Show the neighbour on the left, or the queue when none is left.
		m.activeTab = min(i, len(m.tabs)) - 1
		if m.activeTab < 0 && len(m.tabs) > 0 {
			m.activeTab = 0
		}
	case m.activeTab > i:
		m.activeTab--
	}
}

func (m *Model) openInBrowser() tea.Cmd {
	if m.activeTab < 0 {
		return nil
	}
	return m.openURL(m.tabs[m.activeTab].t)
}

// openURL shows a ticket's web page in the default browser.
func (m *Model) openURL(t ticket.Ticket) tea.Cmd {
	if t.URL == "" {
		return nil
	}
	return m.start("Opening "+t.Key+" in the browser", ops.Background, func(context.Context) (tea.Msg, error) {
		if err := browser.Open(t.URL); err != nil {
			return nil, err
		}
		return browserOpenedMsg{}, nil
	})
}

// canOpen reports whether an attachment of a ticket can be opened: the
// provider reads attachments, and this one is a picture. Any other kind of
// file is left to the platform's own page, since opening it here would
// hand a file from a ticket to whatever program its type starts.
func (m *Model) canOpen(src *source, t ticket.Ticket, id string) bool {
	a, ok := t.Attachment(id)
	_, reads := src.prov.(provider.AttachmentReader)
	return ok && reads && a.Image()
}

// openAttachment shows a picture attached to a ticket in the program the
// machine opens pictures with. The file is read from the platform the
// first time and from the store after that.
func (m *Model) openAttachment(src *source, t ticket.Ticket, id string) tea.Cmd {
	if !m.canOpen(src, t, id) {
		return nil
	}
	a, _ := t.Attachment(id)
	return m.start("Opening "+a.Name, ops.Wait, func(ctx context.Context) (tea.Msg, error) {
		path, err := m.attachmentFile(src, ctx, a)
		if err != nil {
			return nil, err
		}
		if err := m.openFile(path); err != nil {
			return nil, err
		}
		return browserOpenedMsg{}, nil
	})
}

// Update handles one message, then brings the comment box, the pictures
// and the session file in line with what the message changed.
//
// The mouse moving with no button down is handled apart. A terminal reports
// it on every cell the mouse crosses, which makes it the commonest message
// there is, and all it can change is which control is lit: the comment box
// and the pictures stay as they are. When the same thing is lit as before,
// the frame on screen stands and View hands it back without drawing it.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if mm, ok := msg.(tea.MouseMotionMsg); ok && mm.Button == tea.MouseNone {
		m.px, m.py, m.pointed = mm.X, mm.Y, true
		hover := m.under()
		m.still = hover == m.hover
		if !m.still {
			m.fresh = false
		}
		m.hover = hover
		return m, nil
	}
	// The check for tickets changed outside the interface draws nothing
	// either, and comes round every few seconds for as long as the
	// program runs.
	if cmd, ok := m.polled(msg); ok {
		m.still = true
		return m, cmd
	}
	m.still, m.fresh = false, false
	_, cmd := m.update(msg)
	return m, tea.Batch(cmd, m.syncEditors(), m.syncPictures(), m.syncSession())
}

func (m *Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.sizeForm()
		return m, tea.Batch(m.composerPass(msg), m.bodyPass(msg), m.picturePass(msg))

	case composerOpenedMsg:
		return m, m.composerOpened(msg)

	case bodyOpenedMsg:
		return m, m.bodyOpened(msg)

	case bodySaveMsg:
		if s := m.saves[msg.key]; s != nil && s.n == msg.n {
			return m, m.writeBody(msg.key)
		}

	case bodySavedMsg:
		return m, m.bodySaved(msg)

	case bodySetMsg:
		if msg.err != nil {
			m.notice = "The description of " + msg.key + " changed outside tq, and the editor could not take the change: " + msg.err.Error()
		}

	case pictureOpenedMsg:
		return m, m.pictureOpened(msg)

	case editor.Changed:
		if cmd, ok := m.bodyChanged(msg); ok {
			return m, cmd
		}
		return m, m.composerChanged(msg)

	case editor.Unshown:
		if !m.bodyUnshown(msg) {
			m.composerUnshown(msg)
		}

	case editor.Failed:
		if b := m.body; b != nil && b.box != nil && msg.Box == b.box {
			m.notice = "The editor of the description could not " + msg.Op + ": " + msg.Err.Error()
			return m, b.box.Changes()
		}
		if c := m.composer; c != nil && c.box != nil && (msg.Box == nil || msg.Box == c.box) {
			m.notice = "The comment box could not " + msg.Op + ": " + msg.Err.Error()
			if msg.Op == editor.OpPaste {
				m.notice = "Nothing was pasted: " + msg.Err.Error()
			}
			return m, c.box.Changes()
		}

	case draftSaveMsg:
		if c := m.composer; c != nil && c.saves == msg.n {
			m.saveDraft()
		}

	case commentedMsg:
		m.commented(msg)
		return m.update(msg.changed)

	case spinner.TickMsg:
		if !m.ops.Busy() {
			m.spinning = false
			return m, nil
		}
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case ops.DoneMsg:
		if entry := m.ops.Finish(msg); entry.Mode == ops.Write {
			// A write that failed, or that stopped to ask for values,
			// changed nothing: put back what was shown ahead of it.
			_, asked := msg.Msg.(needFieldsMsg)
			if m.undo != nil && (msg.Err != nil || asked) {
				m.undo()
			}
			m.undo = nil
		}
		// A queue stops waiting on a read that ended, whether or not the read
		// brought anything back.
		for _, q := range m.queues {
			delete(q.loads, msg.ID)
		}
		if msg.Err != nil {
			m.clearLoading()
			return m, nil
		}
		if msg.Msg != nil {
			return m.update(msg.Msg)
		}

	case queueLoadedMsg:
		q := m.queues[msg.index]
		if q.stale(fromQueue, msg.seq) {
			return m, nil
		}
		if msg.quiet && m.held() {
			q.src.unread = true
			return m, nil
		}
		q.setSource(fromQueue, msg.tickets)
		q.loading = false
		q.loadedAt = time.Now()

	case bucketLoadedMsg:
		q := m.queues[msg.queue]
		if q.stale(msg.bucket, msg.seq) {
			return m, nil
		}
		if msg.quiet && m.held() {
			q.src.unread = true
			return m, nil
		}
		st := q.page(msg.bucket)
		st.page, st.total, st.more, st.loaded = msg.page, msg.result.Total, msg.result.Next != "", true
		// Keep the cursors up to this page, and add the one for the next.
		st.cursors = append(st.cursors, "")[:max(min(len(st.cursors), msg.page+1), 1)]
		if st.more {
			st.cursors = append(st.cursors, msg.result.Next)
		}
		q.setSource(msg.bucket, msg.result.Tickets)
		q.loading = false
		q.loadedAt = time.Now()

	case ticketLoadedMsg:
		src := msg.src
		if msg.quiet && m.held() {
			src.unread = true
			return m, nil
		}
		for _, tab := range m.tabs {
			if tab.is(src, msg.t.ID) {
				tab.set(msg.t)
				tab.transitions = msg.trs
				tab.loading = false
			}
		}
		if msg.quiet {
			// The sections of an instance are read when the user opens or
			// changes a ticket, and not on a timer.
			return m, nil
		}
		return m, m.readSections(src, msg.t)

	case sectionReadMsg:
		m.sectionRead(msg)

	case meMsg:
		msg.src.me = msg.me

	case labelsMsg:
		msg.src.labels = msg.labels
		for _, tab := range m.tabs {
			tab.main = nil
		}

	case jumpedMsg:
		m.showLoaded(msg)
		return m, m.readSections(msg.src, msg.t)

	case transitionsMsg:
		m.moveMenu(msg.src, msg.t, msg.trs, msg.x, msg.y)

	case usersMsg:
		m.userMenu(msg)

	case pickSearchMsg:
		return m, m.pickSearch(msg)

	case pickFoundMsg:
		m.pickFound(msg)

	case newFieldsMsg:
		return m, m.askNew(msg)

	case fieldMenuMsg:
		m.fieldMenu(msg)

	case needFieldsMsg:
		return m, m.askFields(msg.src, msg.t, msg.tr)

	case changedMsg:
		src := msg.src
		if msg.t.ID != "" {
			m.replaceTicket(src, msg.t)
			for _, tab := range m.tabs {
				if tab.is(src, msg.t.ID) {
					tab.transitions = msg.trs
				}
			}
		}
		m.notice = msg.note
		sections := m.readSections(src, msg.t)
		if m.only != "" {
			return m, sections
		}
		// The change may have moved the ticket into or out of any queue of
		// its source.
		return m, tea.Batch(sections, m.reloadQueuesOf(src))

	case tea.KeyPressMsg:
		if m.blocked() {
			// A form, the tag box, the jump box and the comment box take no
			// keys either while the user waits on a request.
			if msg.String() == "ctrl+c" {
				return m, tea.Quit
			}
			return m, nil
		}
		if m.form != nil {
			switch msg.String() {
			case "ctrl+c":
				return m, tea.Quit
			case "esc":
				m.form = nil
				return m, nil
			}
			return m.formUpdate(msg)
		}
		if m.picker != nil {
			return m, m.pickKey(msg)
		}
		if m.jumping {
			return m, m.jumpKey(msg)
		}
		if cmd, ok := m.composerKey(msg); ok {
			return m, cmd
		}
		if cmd, ok := m.bodyKey(msg); ok {
			return m, cmd
		}
		return m, m.key(msg)

	case tea.MouseMsg:
		// Where the mouse is decides what is drawn as under it: a control
		// with its colours swapped, or the tooltip of a bucket's info mark.
		at := msg.Mouse()
		m.px, m.py, m.pointed = at.X, at.Y, true
		if m.blocked() {
			m.mouse.Cancel()
			m.drag = nil
			m.sel = nil
			m.tabDrag = nil
			m.cancelResize()
			// The button that closes the program works while the user waits
			// on a request, as ctrl+c does.
			if c, ok := msg.(tea.MouseClickMsg); ok && c.Button == tea.MouseLeft && m.at(c.X, c.Y) == idQuit {
				return m, tea.Quit
			}
			return m, nil
		}
		if cmd, ok := m.composerMouse(msg); ok {
			return m, cmd
		}
		if cmd, ok := m.bodyMouse(msg); ok {
			return m, cmd
		}
		var cmds []tea.Cmd
		for _, ev := range m.mouse.Handle(msg, m.at) {
			if m.sel != nil {
				// A selection ends with the button coming up, whatever has
				// opened over the view since it began.
				cmds = append(cmds, m.selectGesture(ev))
				continue
			}
			if m.form != nil {
				cmds = append(cmds, m.formGesture(ev))
				continue
			}
			if m.picker != nil {
				cmds = append(cmds, m.pickGesture(ev))
				continue
			}
			cmds = append(cmds, m.gesture(ev))
		}
		return m, tea.Batch(cmds...)

	default:
		if _, paste := msg.(tea.PasteMsg); paste && m.blocked() {
			return m, nil
		}
		// Anything else is a message one of the form's fields sent itself,
		// pasted text or a cursor blink for the jump box, or a message of
		// the comment box or of a picture, which get every one of them.
		cmd := tea.Batch(m.composerPass(msg), m.bodyPass(msg), m.picturePass(msg))
		if m.form != nil {
			_, formCmd := m.formUpdate(msg)
			return m, tea.Batch(formCmd, cmd)
		}
		if m.picker != nil {
			var pickCmd tea.Cmd
			m.picker.in, pickCmd = m.picker.in.Update(msg)
			return m, tea.Batch(pickCmd, cmd)
		}
		if m.jumping {
			var jumpCmd tea.Cmd
			m.jump, jumpCmd = m.jump.Update(msg)
			return m, tea.Batch(jumpCmd, cmd)
		}
		return m, cmd
	}
	return m, nil
}

// refreshing reports whether the queue on screen is being read again.
func (m *Model) refreshing() bool {
	return m.only == "" && m.activeTab < 0 && len(m.queues[m.activeQueue].loads) > 0
}

// blocked reports whether input is refused: the user is waiting on a read
// they asked for or on a write, or the queue on screen is being read again.
// The view is drawn grey for as long, all but the status bar, which says
// what is being waited on.
func (m *Model) blocked() bool {
	return m.ops.Locked() || m.refreshing()
}

// clearLoading drops the loading marks after a failed read, so a failure
// does not leave a view saying "Loading" for ever.
func (m *Model) clearLoading() {
	if m.ops.Busy() {
		return
	}
	for _, q := range m.queues {
		q.loading = false
	}
	for _, tab := range m.tabs {
		tab.loading = false
	}
}

func (m *Model) key(msg tea.KeyPressMsg) tea.Cmd {
	k := msg.String()
	if k == "ctrl+c" {
		return tea.Quit
	}
	if m.only != "" {
		// No queue was loaded for these to lead to.
		switch k {
		case "tab", "shift+tab":
			return nil
		}
	}
	switch k {
	case "q":
		return tea.Quit
	case "r":
		return m.refresh()
	case "/":
		return m.focusJump()
	case "tab":
		m.activeQueue = (m.activeQueue + 1) % len(m.queues)
		m.activeTab = -1
	case "shift+tab":
		m.activeQueue = (m.activeQueue + len(m.queues) - 1) % len(m.queues)
		m.activeTab = -1
	case "esc":
		// Esc backs out of one thing at a time.
		switch {
		case m.menu != nil:
			m.menu = nil
		case m.sel != nil:
			m.sel = nil
			m.mouse.Cancel()
		case m.drag != nil:
			m.drag = nil
			m.mouse.Cancel()
		case m.resize != nil:
			m.cancelResize()
			m.mouse.Cancel()
		case m.tabDrag != nil:
			m.cancelTabDrag()
			m.mouse.Cancel()
		default:
			if m.only == "" {
				m.activeTab = -1
			}
		}
	case "left":
		if m.activeTab < 0 {
			m.queues[m.activeQueue].scrollSideways(-1)
		}
	case "right":
		if m.activeTab < 0 {
			m.queues[m.activeQueue].scrollSideways(1)
		}
	case "ctrl+w":
		m.closeTab(m.activeTab)
	case "o":
		return m.openInBrowser()
	case "c":
		return m.writeComment()
	case "e":
		return m.editBody()
	case "n":
		return m.newTicket()
	}
	return nil
}

// refresh reloads what is on screen: the open ticket, or the active queue.
func (m *Model) refresh() tea.Cmd {
	if m.activeTab >= 0 {
		tab := m.tabs[m.activeTab]
		tab.loading = true
		return m.loadTicket(tab.src, tab.t.ID, tab.t.Key)
	}
	if m.only != "" {
		// The one ticket has not loaded yet: try it again.
		return m.loadByID(m.onlySrc, m.only)
	}
	return m.loadQueue(m.activeQueue)
}

// at reports the layer under a cell in the last frame drawn.
func (m *Model) at(x, y int) string {
	if m.comp == nil {
		m.comp = m.compose()
	}
	return m.comp.Hit(x, y).ID()
}

func (m *Model) gesture(ev hit.Event) tea.Cmd {
	if m.menu != nil {
		return m.menuGesture(ev)
	}
	switch ev.Kind {
	case hit.Click:
		m.notice = ""
		// A click anywhere but the jump box gives the keyboard back.
		if kind, _ := splitID(ev.ID); m.jumping && kind != idJump {
			m.blurJump()
		}
		return m.click(ev)
	case hit.RightClick:
		m.menuFor(ev)
	case hit.Wheel:
		m.scroll(ev)
	case hit.DragStart:
		m.startDrag(ev)
	case hit.DragMove:
		if m.resize != nil {
			m.resizeTo(ev.X)
		}
		if m.tabDrag != nil {
			m.dragTabTo(ev.X)
		}
		if m.drag != nil {
			m.drag.x, m.drag.y = ev.X, ev.Y
			m.drag.over = m.queues[m.activeQueue].laneName(ev.Over)
		}
	case hit.Drop:
		if m.resize != nil {
			return m.endResize()
		}
		if m.tabDrag != nil {
			m.tabDrag = nil
			return nil
		}
		return m.drop(ev)
	}
	return nil
}

// menuGesture handles the mouse while the context menu is open. A click on
// an item runs it; a click anywhere but the menu closes it and does nothing
// else.
func (m *Model) menuGesture(ev hit.Event) tea.Cmd {
	kind, n := splitID(ev.ID)
	switch ev.Kind {
	case hit.Click:
		if kind == idMenu {
			return nil
		}
		items := m.menu.items
		if kind == idMenuItem && n >= 0 && n < len(items) && items[n].run == nil {
			// A heading inside the menu does nothing.
			return nil
		}
		m.menu = nil
		if kind == idMenuItem && n >= 0 && n < len(items) {
			return items[n].run()
		}
	case hit.RightClick:
		m.menu = nil
		m.menuFor(ev)
	case hit.Wheel:
		m.menu.offset += ev.DY
	}
	return nil
}

// menuFor opens the context menu when the gesture is on a ticket.
func (m *Model) menuFor(ev hit.Event) {
	if m.activeTab >= 0 {
		return
	}
	if m.checkMenuFor(ev) {
		return
	}
	kind, n := splitID(ev.ID)
	q := m.queues[m.activeQueue]
	switch kind {
	case idRow, idCard, idMore:
		if n >= 0 && n < len(q.tickets) {
			m.notice = ""
			m.openMenu(q.src, q.tickets[n], ev.X, ev.Y)
		}
	}
}

func (m *Model) click(ev hit.Event) tea.Cmd {
	if m.activeTab < 0 && m.only == "" {
		if cmd, ok := m.checkClick(ev); ok {
			return cmd
		}
	}
	kind, n := splitID(ev.ID)
	switch kind {
	case idQueueTab:
		if n >= 0 && n < len(m.queues) {
			m.activeQueue = n
			m.activeTab = -1
		}
	case idTicketTab:
		if n >= 0 && n < len(m.tabs) {
			m.activeTab = n
		}
	case idTabClose:
		m.closeTab(n)
	case idRow, idCard:
		q := m.queues[m.activeQueue]
		if n >= 0 && n < len(q.tickets) {
			return m.openTicket(q.src, q.tickets[n])
		}
	case idMore:
		m.menuFor(ev)
	case idRowLink:
		q := m.queues[m.activeQueue]
		if n >= 0 && n < len(q.tickets) {
			t := q.tickets[n]
			return m.copy(t.URL, "link to "+t.Key)
		}
	case idJump:
		return m.focusJump()
	case idPagePrev:
		return m.turnPage(n, -1)
	case idPageNext:
		return m.turnPage(n, 1)
	case idGear:
		m.viewMenu(ev.X, ev.Y)
	case idLeft:
		m.queues[m.activeQueue].scrollSideways(-1)
	case idRight:
		m.queues[m.activeQueue].scrollSideways(1)
	case idRefresh:
		return m.refresh()
	case idQuit:
		return tea.Quit
	case idNew:
		return m.newTicket()
	case idStatus:
		m.ops.Dismiss()
	case idOpen:
		return m.openInBrowser()
	case idCopyLink:
		if m.activeTab >= 0 {
			t := m.tabs[m.activeTab].t
			return m.copy(t.URL, "link to "+t.Key)
		}
	case idComment:
		return m.writeComment()
	case idCommentSend:
		return m.sendComment()
	case idCommentDiscard:
		m.discardComment()
	case idCommentKind:
		m.pickCommentKind(n)
	case idFile:
		if m.activeTab >= 0 {
			if tab := m.tabs[m.activeTab]; n >= 0 && n < len(tab.files) {
				return m.openAttachment(tab.src, tab.t, tab.files[n])
			}
		}
	case idPart:
		if m.activeTab >= 0 && m.activeTab < len(m.tabs) {
			m.showPart(m.tabs[m.activeTab], n)
		}
	case idCommentOrder:
		src := m.shownSource()
		err := src.prefs.SetCommentsOldestFirst(!src.prefs.CommentsOldestFirst)
		for _, tab := range m.tabs {
			tab.main = nil
		}
		if err != nil {
			m.notice = "The setting is on for now, but saving it failed: " + err.Error()
		}
	case idCommentCopy:
		if m.activeTab >= 0 {
			if t := m.tabs[m.activeTab].t; n >= 0 && n < len(t.Comments) {
				c := t.Comments[n]
				return m.copy(commentText(c), "the comment by "+c.Author)
			}
		}
	case idSection:
		m.sectionMenu(n, ev.X, ev.Y)
	case idLink:
		// A linked ticket opens as a ticket of a queue does: in a tab of
		// its own, or in the tab it already has.
		if m.activeTab >= 0 {
			if tab := m.tabs[m.activeTab]; n >= 0 && n < len(tab.t.Links) {
				return m.openTicket(tab.src, tab.t.Links[n].Ticket())
			}
		}
	case idMove, idAssign, idField, idAction:
		if m.activeTab < 0 {
			return nil
		}
		tab := m.tabs[m.activeTab]
		src := tab.src
		switch {
		case kind == idAction:
			if n >= 0 && n < len(src.actions) {
				return m.runAction(src, src.actions[n], tab.t)
			}
		case kind == idMove:
			m.moveMenu(src, tab.t, tab.transitions, ev.X, ev.Y)
		case kind == idAssign:
			m.assignMenu(src, tab.t, ev.X, ev.Y)
		case n >= 0 && n < len(tab.fields):
			name := tab.fields[n]
			if tab.copies(name) {
				return m.copy(tab.t.Field(name).String(), tab.t.Field(name).String())
			}
			return m.editField(tab, name, ev.X, ev.Y)
		}
	}
	return nil
}

// scroll applies one wheel notch to whatever is under the pointer.
func (m *Model) scroll(ev hit.Event) {
	if m.activeTab >= 0 {
		// Beside the main column the sidebar scrolls on its own.
		tab := m.tabs[m.activeTab]
		if tab.sideX > 0 && ev.X >= tab.sideX {
			tab.sideOffset += ev.DY * wheelStep
		} else {
			tab.offset += ev.DY * wheelStep
		}
		return
	}
	q := m.queues[m.activeQueue]
	if ev.DX != 0 {
		q.scrollSideways(ev.DX)
		return
	}
	if q.cfg.Layout != profile.LayoutBoard {
		q.offset += ev.DY * wheelStep
		return
	}
	// On a board the wheel moves the cards of the lane it is over.
	if name := q.laneName(ev.ID); name != "" && q.laneScroll != nil {
		q.laneScroll[strings.ToLower(name)] += ev.DY
	}
}

// startDrag picks up a card, a ticket tab or the edge of a table column. A
// drag that starts anywhere else selects text. Anything new that can be
// dragged is given its drag here, before the selection takes it.
func (m *Model) startDrag(ev hit.Event) {
	kind, n := splitID(ev.ID)
	if kind == idTicketTab {
		m.startTabDrag(n)
		return
	}
	if kind == idEdge && m.activeTab < 0 {
		m.startResize(ev.X, n)
		return
	}
	if kind != idCard || m.activeTab >= 0 {
		m.startSelect(ev)
		return
	}
	if m.comp == nil {
		return
	}
	layer := m.comp.GetLayer(ev.ID)
	if layer == nil || n < 0 || n >= len(m.queues[m.activeQueue].tickets) {
		return
	}
	m.notice = ""
	m.drag = &drag{index: n, x: ev.X, y: ev.Y, dx: ev.X - layer.GetX(), dy: ev.Y - layer.GetY()}
}

// grey draws every row of the frame but the status bar in one grey, with
// no colours or backgrounds of its own.
func (m *Model) grey(frame string) string {
	rows := strings.Split(frame, "\n")
	for i := range len(rows) - statusRows {
		rows[i] = m.styles.Disabled.Render(ansi.Strip(rows[i]))
	}
	return strings.Join(rows, "\n")
}

// View draws the frame and keeps it for hit testing.
func (m *Model) View() tea.View {
	if m.still && m.fresh {
		return m.last
	}
	m.comp = m.compose()
	// What is under the mouse changes without the mouse moving: the view
	// scrolls, a menu opens, input is refused. The frame is composed again
	// when it has, so that what is lit is what a click would act on.
	if hover := m.under(); hover != m.hover {
		m.hover = hover
		m.comp = m.compose()
	}
	frame := m.render()
	if m.blocked() {
		frame = m.grey(frame)
	}
	v := tea.NewView(frame)
	v.AltScreen = true
	// All motion, so the mouse over an info mark shows its tooltip.
	v.MouseMode = tea.MouseModeAllMotion
	// The comment box draws itself again when the window gets the keyboard
	// back, which is when a terminal most often loses its picture.
	v.ReportFocus = true
	v.WindowTitle = "tui-q"
	if m.only != "" {
		v.WindowTitle = m.onlyKey()
	}
	m.last, m.fresh = v, true
	return v
}
