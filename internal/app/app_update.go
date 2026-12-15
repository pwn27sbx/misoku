package app

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/pwn27sbx/misoku/internal/content"
	"github.com/pwn27sbx/misoku/internal/core"
	"github.com/pwn27sbx/misoku/internal/gitsync"
	"github.com/pwn27sbx/misoku/internal/globalgraph"
	"github.com/pwn27sbx/misoku/internal/graph"
	"github.com/pwn27sbx/misoku/internal/i18n"
	"github.com/pwn27sbx/misoku/internal/keymap"
	"github.com/pwn27sbx/misoku/internal/preview"
	"github.com/pwn27sbx/misoku/internal/sidebar"

	tea "github.com/charmbracelet/bubbletea"
)

// Update routes events down and handles events emitted up from child
// components. Whatever the event, a link index build it asked for (see
// refreshGraph), a layout of the global map (see startGlobalMap) and a scan
// of the open note's unlinked mentions (see requestMentions) start
// afterwards, in commands of their own.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	if nm, ok := next.(Model); ok {
		nm.syncNoteDisplay()
		nm.prepareRich()
		build, layout, mentions := nm.startLinkIndex(), nm.startGlobalMap(), nm.startMentionScan()
		tutor := nm.tutorSyncCurrent()
		hooks := nm.tutorAfterUpdate()
		if build != nil || layout != nil || mentions != nil || tutor != nil || hooks != nil {
			return nm, tea.Batch(cmd, build, layout, mentions, tutor, hooks)
		}
		return nm, cmd
	}
	return next, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.endLeaderUnderDialog()
	switch msg := msg.(type) {
	case CheckWorkspaceMsg:
		return m, tea.Batch(m.startWorkspaceScan(), m.autoSync())
	case recoveryLoadedMsg:
		m.applyRecovery(msg)
		return m, nil
	case PreviewRefreshMsg:
		m.refreshPreview(msg)
		return m, nil
	case leaderGuideMsg:
		m.openLeaderGuide(msg)
		return m, nil
	case workspaceScannedMsg:
		m.tutorBTreeScanned(msg.pages)
		m.applyWorkspaceScan(msg)
		return m, checkWorkspaceLater()
	case linkIndexedMsg:
		m.applyLinkIndex(msg)
		return m, nil
	case closedStatusMsg:
		m.finishClosedStatus(msg)
		return m, nil
	case finderLinesLoadedMsg:
		m.applyFinderLines(msg)
		return m, nil
	case mentionsScannedMsg:
		m.applyMentions(msg)
		return m, nil
	case mentionsLinkedMsg:
		m.finishLinkMentions(msg)
		return m, nil
	case globalMapMsg:
		m.applyGlobalMap(msg)
		return m, nil
	case relinksPlannedMsg:
		m.askRelinks(msg)
		return m, nil
	case relinksAppliedMsg:
		m.finishRelinks(msg)
		return m, m.settleEditor(msg)
	case SyncNowMsg:
		// Opening a listed vault is the only sender: the sync it starts is
		// the on-open one the tutorial waits for (E12).
		m.syncOpen = true
		return m, m.requestSync()
	case core.SyncMsg:
		return m, m.requestSync()
	case syncDoneMsg:
		return m, m.finishSync(msg)
	case core.SyncStatusMsg:
		return m, m.requestSyncStatus()
	case lockRemovedMsg:
		return m, m.lockRemoved(msg)
	case syncStatusMsg:
		m.showSyncStatus(msg)
		return m, nil
	case core.SyncSetupMsg:
		return m, m.startSetup()
	case setupMsg:
		return m, m.showSetup(msg)
	case setupSignedInMsg:
		return m, m.setupNext(msg.s, gitsync.SetupAnswer{OK: true})
	case syncSignedInMsg:
		return m, m.syncSignedIn(msg)
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.flushPreview()
		m.updateLayout()
		m.refreshRich()
		m.offerChooseView()
		m.offerLearn()
		return m, nil
	case viewChosenMsg:
		if msg.err != nil {
			m.setError(i18n.T(i18n.AppViewChooserErr, msg.err.Error()))
		}
		m.offerLearn()
		return m, nil
	case tutorialDoneMsg:
		m.finishTutorial(msg)
		return m, tea.EnableMouseAllMotion
	case learnChosenMsg:
		if msg.err != nil {
			m.setError(i18n.T(i18n.AppLearnNotSaved, msg.err.Error()))
		}
		if msg.route != "" {
			return m, m.startTutorial(msg.route)
		}
		return m, nil
	case tutorSaveMsg:
		if msg.err != nil {
			m.setTutorSaveError(msg.err)
		}
		return m, nil
	case settingsSavedMsg:
		m.tutorDefer("settings_saved", "")
		return m, nil
	case tutorOpenMsg:
		if m.tutor == nil || !m.tutor.hasCurrent || m.tutor.current.ID != msg.lesson {
			return m, nil
		}
		m.tutor.configAtOpen = msg.config
		return m, m.tutorDiskCmd(m.tutor.current)
	case tutorDiskMsg:
		if m.tutor == nil || !m.tutor.hasCurrent || m.tutor.current.ID != msg.lesson || !msg.changed {
			return m, nil
		}
		return m, m.tutorChanged(m.tutor.current, msg.before)
	case tutorFlashMsg:
		if m.tutor != nil && m.tutor.flashSeq == msg.seq {
			m.tutor.flash = ""
		}
		return m, nil
	case core.StatusMsg:
		m.say(msg.Text, msg.Error)
		return m, nil
	case core.MessagesMsg:
		m.openMessages()
		return m, nil
	case historyListedMsg:
		return m, m.showHistory(msg)
	case historyVersionMsg:
		m.applyHistoryVersion(msg)
		return m, nil
	case tea.KeyMsg:
		// A key clears the bar's message, except while a step of the sync
		// setup runs: the bar keeps saying so until its result arrives.
		// An error stays until Esc, which then still does what it always
		// does (leave insert mode, close a dialog).
		switch {
		case m.setupBusy:
			if bar := m.setupBar(); m.status != bar || m.statusErr {
				m.setStatus(bar)
			}
		case !m.statusErr || msg.Type == tea.KeyEsc:
			m.clearStatus()
		}
		m.keyCount++
	}

	// Modal layers own all input while open.
	if m.saveAs != nil {
		return m, m.saveAs.update(&m, msg)
	}
	if m.confirm != nil {
		switch msg.(type) {
		case tea.KeyMsg, tea.MouseMsg:
			cmd, _ := m.confirm.update(&m, msg)
			return m, cmd
		}
		return m, nil
	}
	if m.finder != nil {
		return m, m.finder.update(&m, msg)
	}
	if m.themes != nil {
		return m, m.themes.update(&m, msg)
	}
	if m.browser != nil {
		return m, m.browser.update(&m, msg)
	}
	if m.history != nil {
		return m, m.history.update(&m, msg)
	}
	if m.datePick != nil {
		switch msg.(type) {
		case tea.KeyMsg, tea.MouseMsg:
			return m, m.datePick.update(&m, msg)
		}
		return m, nil
	}
	if m.promptBox != nil {
		return m, m.promptBox.update(&m, msg)
	}
	if m.menuBox != nil {
		switch msg.(type) {
		case tea.KeyMsg, tea.MouseMsg:
			return m, m.menuBox.update(&m, msg)
		}
		return m, nil
	}
	if m.viewChooser != nil {
		switch msg.(type) {
		case tea.KeyMsg, tea.MouseMsg:
			return m, m.viewChooser.update(&m, msg)
		}
		return m, nil
	}
	if m.palette != nil {
		return m, m.palette.update(&m, msg)
	}
	// Esc while a step of the sync setup runs stops it, but only in normal
	// mode with nothing open: otherwise Esc does what it always does (leave
	// insert, command or visual mode, a rename), and a second Esc cancels.
	if k, ok := msg.(tea.KeyMsg); ok && k.Type == tea.KeyEsc && m.setupBusy &&
		m.content.Mode() == content.ModeNormal && !m.sidebar.IsBusy() {
		return m, m.cancelSetupStep()
	}

	// What reads the preview's last compile (its hits and blocks), or the
	// note as a whole, sees the latest edit.
	switch msg.(type) {
	case preview.HitMsg, preview.MoveBlockMsg, preview.AddBlockMsg, core.FollowLinkMsg, content.FollowWikiLinkMsg,
		core.ThemeMsg, core.VimSaveMsg, core.VimQuitMsg, core.ExportMsg:
		m.flushPreview()
	}

	if m.noteView == viewRich {
		if cmd, handled := m.richKey(msg); handled {
			return m, cmd
		}
	}

	switch msg := msg.(type) {
	case core.PageSelectedMsg:
		if msg.Preview {
			m.tutorBNotePreviewed()
		}
		if msg.KeepFocus {
			keep := m.focus
			m.openFile(msg.ID)
			return m, m.focusPane(keep)
		}
		return m, m.openFile(msg.ID)
	case core.FindRequestMsg:
		return m, m.openFinder()
	case core.RichViewMsg:
		return m, m.toggleRichView()
	case core.GraphMsg:
		return m, m.openGraph()
	case core.GlobalGraphMsg:
		return m, m.openGlobalGraph()
	case graph.OpenMsg:
		return m, m.openFile(msg.ID)
	case globalgraph.OpenMsg:
		return m, m.openGlobalNode(msg)
	case graph.SelectMsg:
		m.previewNote(msg.ID)
		return m, nil
	case globalgraph.SelectMsg:
		m.previewNote(msg.ID)
		return m, nil
	case preview.HitMsg:
		return m, m.handleViewHit(msg.Hit)
	case core.FollowLinkMsg:
		return m, m.followEditorLink(msg)
	case content.FollowWikiLinkMsg:
		return m, m.followEnterLink(msg.Link)
	case preview.MoveBlockMsg:
		if m.activeBuffer() != nil {
			m.setDocLines(moveBlock(m.docLines(), msg.Line, msg.End, msg.To))
		}
		return m, nil
	case preview.AddBlockMsg:
		return m, m.addBlockAfter(msg.After)
	case core.CopyMsg:
		return m, m.copyText(msg.Text)
	case toastExpiredMsg:
		if msg.id == m.toastSeq {
			m.toast = ""
		}
		return m, nil
	case core.SlashActionMsg:
		switch msg.Action {
		case "page":
			parent := m.sidebar.ContextParentID()
			if b := m.activeBuffer(); b != nil && !b.draft() {
				parent = b.id
			}
			return m, m.newDraft(parent)
		case "link":
			return m, m.openLinkPicker()
		case "template":
			return m, m.openTemplatePicker()
		case "wikilink":
			if m.inlineLinkSuggestions() {
				return m, m.openLinkList()
			}
			cmd := m.openLinkPicker()
			m.finder.wiki = true
			if b := m.activeBuffer(); b != nil {
				m.finder.current, m.finder.currentText = b.id, m.content.Value()
			}
			m.finder.refilter()
			m.tutorBLinkFooter()
			return m, cmd
		}
		if msg.Action == "media:paste" {
			return m, m.content.PasteClipboard()
		}
		if kind, ok := strings.CutPrefix(msg.Action, "media:"); ok {
			return m, m.pickMedia(kind)
		}
		return m, nil
	case core.ClipboardImageMsg:
		m.attachPastedImage(msg)
		return m, nil
	case linkSourceMsg:
		m.content.OpenLinkList(msg.notes, msg.request)
		return m, nil
	case mediaPickedMsg:
		switch {
		case msg.unavailable:
			return m, m.openFileBrowser(msg.kind)
		case msg.err != nil:
			m.setError(i18n.T(i18n.AppFileDialogFailed, msg.err.Error()))
		case msg.cancelled || msg.path == "":
			m.setStatus("")
		default:
			m.attachMedia(msg.kind, msg.path)
		}
		return m, nil
	case core.ThemeMsg:
		if msg.Name == "" {
			return m, m.openThemePicker()
		}
		m.setThemeByName(msg.Name)
		return m, nil
	case core.SettingsMsg:
		return m, m.OpenSettings()
	case core.HistoryMsg:
		return m, m.requestHistory()
	case core.DailyNoteMsg:
		return m, m.openDailyNote()
	case core.TagsMsg:
		return m, m.openTagPicker()
	case core.StatusFilterMsg:
		return m, m.openStatusFinder(msg.Status)
	case core.PageCreatedMsg:
		return m, m.newDraft(msg.Page.ParentID)
	case sidebar.CreateRequestMsg:
		return m, m.requestCreate(msg.ParentID, msg.Name)
	case sidebar.EditApplyMsg:
		if msg.Leave {
			return m, m.requestLeavePlan(msg.Folders)
		}
		return m, m.requestDirPlan(msg.Folders)
	case leavePlannedMsg:
		m.confirmLeaveEditor(msg)
		return m, nil
	case core.PageUpdatedMsg:
		return m, m.renamePage(msg.Page.ID, msg.Page.Title)
	case core.PageDeletedMsg:
		m.confirmDelete(msg.ID)
		return m, nil
	case core.VimSaveMsg:
		return m, m.handleSave(msg)
	case core.VimQuitMsg:
		return m, m.handleQuit(msg)
	case core.VimCloseBufferMsg:
		return m, m.closeBuffer(m.active, msg.Force)
	case core.ExportMsg:
		return m, m.exportPDF(msg.Path)
	case core.VimNewBufferMsg:
		return m, m.newDraft(m.sidebar.ContextParentID())
	case core.VimEditMsg:
		// ":e name" opens the note a [[link]] would, and starts it as an
		// unresolved link does.
		m.tutorDefer("note_opened", strings.TrimSuffix(msg.Target, ".md"))
		return m, m.followWikiLink(core.ParseWikiLink(msg.Target), m.openInCurrentBuffer)
	case tea.MouseMsg:
		return m, m.handleMouse(msg)
	case fileManagerDoneMsg:
		m.fileManagerDone(msg)
		return m, nil
	case tea.KeyMsg:
		// M in the explorer hands the screen to Neovim's mini.files; the
		// sidebar has no say in it, so it is caught here.
		if m.focus == focusSidebar && m.viewMode != viewModeDashboard && !m.leaderPending &&
			!m.sidebar.IsBusy() && m.keys.Direct(keymap.ExplorerFileManager, msg.String()) {
			return m, m.openFileManager()
		}
		return m, m.handleKey(msg)
	}

	// Anything else (cursor blinks etc.) goes to the components that animate.
	var c1, c2 tea.Cmd
	m.sidebar, c1 = m.sidebar.Update(msg)
	ver := m.content.Version()
	m.content, c2 = m.content.Update(msg)
	if m.noteView == viewReading && m.content.Version() != ver {
		m.syncPreview() // a pasted text: the view draws from the compile
	}
	return m, tea.Batch(c1, c2)
}

func (m *Model) handleSave(msg core.VimSaveMsg) tea.Cmd {
	b := m.activeBuffer()
	if b == nil {
		m.setError(i18n.T(i18n.AppNoFileName))
		return nil
	}
	if msg.Path != "" {
		dir, name := path.Split(strings.TrimPrefix(filepath.ToSlash(msg.Path), "/"))
		cmd, err := m.saveBufferAs(b, dir, name)
		if err != nil {
			m.setError(err.Error())
			return nil
		}
		return cmd
	}
	return m.saveBuffer(b, nil)
}

func (m *Model) handleQuit(msg core.VimQuitMsg) tea.Cmd {
	if msg.Save {
		if b := m.activeBuffer(); b != nil {
			return m.saveBuffer(b, func(m *Model) tea.Cmd { return m.requestQuit(false) })
		}
	}
	return m.requestQuit(msg.Force)
}

// renamePage renames a note or folder from the explorer; its tabs follow it.
// The command plans the rewrite of the links that named it (S1, S3) from
// the note list as it was before the rename.
func (m *Model) renamePage(id, title string) tea.Cmd {
	m.stashActive()
	before := append([]core.Page(nil), m.notes...)
	updated, err := m.store.Rename(id, title)
	if err != nil {
		m.setError(i18n.T(i18n.AppRenameFailed, err.Error()))
		return nil
	}
	activeBefore := m.active
	m.remapBuffers(id, updated.ID)
	m.reloadTree()
	m.sidebar.SetSelectedID(updated.ID)
	if b := m.activeBuffer(); b != nil && m.active != activeBefore {
		m.content.SetBuffer(b.page(), false)
		m.preview.SetBaseDir(m.noteDir(b))
		m.preview.SetPage(b.page())
		m.sidebar.SetActiveID(b.id)
	}
	renamed := i18n.T(i18n.AppRenamedTo, updated.ID)
	m.setStatus(renamed)
	return m.planRelinks(relinkJob{renamed: renamed, before: before, moves: []core.Move{{From: id, To: updated.ID}}})
}

func (m *Model) confirmDelete(id string) {
	p, err := m.store.Get(id)
	if err != nil {
		m.setError(i18n.T(i18n.AppNotFound, id))
		return
	}
	trashed, gone := i18n.AppDeleteFile, i18n.AppDeleteFileGone
	if p.IsFolder {
		trashed, gone = i18n.AppDeleteFolder, i18n.AppDeleteFolderGone
	} else if sidecar := strings.TrimSuffix(id, ".md"); sidecar != id {
		if info, err := os.Stat(filepath.Join(m.store.Root(), filepath.FromSlash(sidecar))); err == nil && info.IsDir() {
			trashed, gone = i18n.AppDeleteNote, i18n.AppDeleteNoteGone
		}
	}
	msg := []string{i18n.T(trashed), i18n.T(i18n.AppDeleteRestore)}
	if !core.HasTrash() {
		msg = []string{i18n.T(gone), i18n.T(i18n.AppDeleteForGood)}
	}
	m.confirm = &confirmDialog{
		title:   i18n.T(i18n.AppDeleteTitle, id),
		message: msg,
		buttons: []string{i18n.T(i18n.AppDelete), i18n.T(i18n.AppCancel)},
		danger:  true,
		onChoose: func(m *Model, choice int) tea.Cmd {
			if choice != 0 {
				return nil
			}
			if err := m.store.Delete(id); err != nil {
				m.setError(i18n.T(i18n.AppDeleteFailed, err.Error()))
				return nil
			}
			m.dropBuffersUnder(id)
			m.reloadTree()
			m.refreshModified()
			m.setStatus(i18n.T(i18n.AppDeleted, id))
			if len(m.buffers) == 0 && len(m.store.List()) == 0 {
				m.goHome()
			}
			return nil
		},
	}
}
