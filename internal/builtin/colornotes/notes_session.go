package colornotes

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	"github.com/scriptk1d/nothing/code"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/markdown"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

type notesSession struct {
	store      *store.NotesStore
	cfgStore   *store.ConfigStore
	ctx        core.SessionContext
	folders    *ui.Signal[[]string]
	notes      *ui.Signal[[]store.NoteItem]
	collapsed  *ui.Signal[map[string]bool]
	selFolder  *ui.Signal[string]
	activePath *ui.Signal[string]

	titleDraft  *ui.Signal[string]
	folderDraft *ui.Signal[string]

	showNewFolder   *ui.Signal[bool]
	newFolderDraft  *ui.Signal[string]
	showRenFolder   *ui.Signal[bool]
	renFolderDraft  *ui.Signal[string]
	confirmDelNote  *ui.Signal[bool]
	showEncryptBar  *ui.Signal[bool]
	encryptPass     *ui.Signal[string]
	showEncryptPass *ui.Signal[bool]
	unlockPass      *ui.Signal[string]
	unlockErr       *ui.Signal[string]

	viewMode   *ui.Signal[int] // 0: Edit, 1: Split, 2: Preview
	splitRatio *ui.Signal[float32]
	buf        *code.Buffer
	edState    *code.State
	mdText     *ui.Signal[string]
	switching  bool
}

func isNoteTriggerKeyword(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "note", "notes", "memo", "scratch", "scratchpad", "md", "markdown", "便签", "随手记", "笔记":
		return true
	default:
		return false
	}
}

func newNotesSession(notesStore *store.NotesStore, cfgStore *store.ConfigStore, ctx core.SessionContext) *notesSession {
	if cfgStore != nil {
		if customDir := strings.TrimSpace(cfgStore.Get().NotesDir); customDir != "" && customDir != notesStore.RootDir() {
			_ = notesStore.SetRootDir(core.ExpandUserPath(customDir))
		}
	}

	payText := strings.TrimSpace(ctx.Payload.Text)
	if !ctx.Payload.IsEmpty() && payText != "" && payText != strings.TrimSpace(ctx.Query) && !isNoteTriggerKeyword(payText) {
		_, _ = notesStore.CreateNote("", "", ctx.Payload.Text)
	}

	folders := notesStore.Folders()
	notes := notesStore.Notes()

	var initialNote store.NoteItem
	if len(notes) > 0 {
		initialNote = notes[0]
	}

	initText := ""
	if !initialNote.Encrypted || initialNote.Unlocked {
		initText = initialNote.Content
	}

	buf := code.NewBuffer(initText)
	buf.SetLanguage(code.LanguageFor("note.md"))

	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("过滤文件树中的分类与 Markdown 笔记…", "Filter folders & Markdown notes…"))
	}
	if ctx.SubInput != nil {
		ctx.SubInput.Set("")
	}

	ns := &notesSession{
		store:           notesStore,
		cfgStore:        cfgStore,
		ctx:             ctx,
		folders:         ui.NewSignalFunc(folders, nil),
		notes:           ui.NewSignalFunc(notes, nil),
		collapsed:       ui.NewSignalFunc(map[string]bool{}, nil),
		selFolder:       ui.NewSignal(initialNote.Folder),
		activePath:      ui.NewSignal(initialNote.RelPath),
		titleDraft:      ui.NewSignal(initialNote.Title),
		folderDraft:     ui.NewSignal(initialNote.Folder),
		showNewFolder:   ui.NewSignal(false),
		newFolderDraft:  ui.NewSignal(""),
		showRenFolder:   ui.NewSignal(false),
		renFolderDraft:  ui.NewSignal(""),
		confirmDelNote:  ui.NewSignal(false),
		showEncryptBar:  ui.NewSignal(false),
		encryptPass:     ui.NewSignal(""),
		showEncryptPass: ui.NewSignal(false),
		unlockPass:      ui.NewSignal(""),
		unlockErr:       ui.NewSignal(""),
		viewMode:        ui.NewSignal(1),
		splitRatio:      ui.NewSignal[float32](52),
		buf:             buf,
		// NoAutoClose strictly disables bracket/quote/backtick auto-pairing so typing ``` code blocks never inserts extra symbols.
		edState: &code.State{
			Buffer:      buf,
			NoAutoClose: true,
			SoftWrap:    true,
			Theme:       &code.Theme{Transparent: true},
		},
		mdText: ui.NewSignal(initText),
	}

	buf.OnEdit(func(_, _ code.Snapshot, _ []code.Change) {
		if ns.switching {
			return
		}
		cur, ok := ns.currentNotePeek()
		if !ok || (cur.Encrypted && !cur.Unlocked) {
			return
		}
		text := ns.buf.String()
		ns.mdText.Set(text)
		_ = ns.store.SaveNoteContent(cur.RelPath, text)
		ns.refreshSignalsKeepSelection(cur.RelPath)
	})

	return ns
}

func (ns *notesSession) ManifestID() string  { return "color_notes" }
func (ns *notesSession) FeatureCode() string { return "notes.scratchpad" }
func (ns *notesSession) Title() string {
	return i18n.T("随手记 · Markdown 笔记", "Markdown Notes")
}
func (ns *notesSession) Icon() *ui.SVG        { return uikit.IconNote }
func (ns *notesSession) PreferredWidth() int  { return 1080 }
func (ns *notesSession) PreferredHeight() int { return 660 }
func (ns *notesSession) Close()               { ns.store.Flush() }

func (ns *notesSession) currentNotePeek() (store.NoteItem, bool) {
	rel := ns.activePath.Peek()
	if rel == "" {
		return store.NoteItem{}, false
	}
	return ns.store.GetNote(rel)
}

func (ns *notesSession) refreshSignalsKeepSelection(targetRel string) {
	ns.folders.Set(ns.store.Folders())
	list := ns.store.Notes()
	ns.notes.Set(list)
	if targetRel != "" {
		for _, it := range list {
			if it.RelPath == targetRel {
				return
			}
		}
	}
	if len(list) > 0 {
		ns.selectNote(list[0].RelPath)
	} else {
		ns.activePath.Set("")
		ns.titleDraft.Set("")
		ns.buf.Reset("")
		ns.mdText.Set("")
	}
}

func (ns *notesSession) selectNote(relPath string) {
	item, ok := ns.store.GetNote(relPath)
	if !ok {
		return
	}
	ns.switching = true
	ns.confirmDelNote.Set(false)
	ns.activePath.Set(item.RelPath)
	ns.selFolder.Set(item.Folder)
	ns.titleDraft.Set(item.Title)
	ns.folderDraft.Set(item.Folder)
	ns.showEncryptBar.Set(false)
	ns.encryptPass.Set("")
	ns.unlockPass.Set("")
	ns.unlockErr.Set("")

	if item.Encrypted && !item.Unlocked {
		ns.buf.Reset("")
		ns.mdText.Set("")
	} else {
		ns.buf.Reset(item.Content)
		ns.mdText.Set(item.Content)
	}
	ns.switching = false
}

func (ns *notesSession) createNewNote() {
	ns.createNewNoteInFolder(ns.selFolder.Peek())
}

func (ns *notesSession) createNewNoteInFolder(folder string) {
	created, err := ns.store.CreateNote(folder, "", "# ")
	if err != nil {
		ns.toast(err.Error())
		return
	}
	if folder != "" {
		ns.expandFolderAncestors(folder)
	}
	ns.refreshSignalsKeepSelection(created.RelPath)
	ns.selectNote(created.RelPath)
}

func (ns *notesSession) duplicateNoteByPath(relPath string) {
	cur, ok := ns.store.GetNote(relPath)
	if !ok || (cur.Encrypted && !cur.Unlocked) {
		return
	}
	body := cur.Content
	if relPath == ns.activePath.Peek() {
		body = ns.buf.String()
	}
	created, err := ns.store.CreateNote(cur.Folder, cur.Title+"-copy", body)
	if err != nil {
		ns.toast(err.Error())
		return
	}
	ns.refreshSignalsKeepSelection(created.RelPath)
	ns.selectNote(created.RelPath)
}

func (ns *notesSession) duplicateCurrentNote() {
	ns.duplicateNoteByPath(ns.activePath.Peek())
}

func (ns *notesSession) deleteNoteByPath(relPath string) {
	if relPath == "" {
		return
	}
	remaining := ns.store.DeleteNote(relPath)
	ns.confirmDelNote.Set(false)
	ns.folders.Set(ns.store.Folders())
	ns.notes.Set(remaining)
	if len(remaining) > 0 {
		if ns.activePath.Peek() == relPath {
			ns.selectNote(remaining[0].RelPath)
		}
	} else {
		ns.activePath.Set("")
		ns.titleDraft.Set("")
		ns.switching = true
		ns.buf.Reset("")
		ns.mdText.Set("")
		ns.switching = false
	}
	ns.toast(i18n.T("已删除笔记: ", "Deleted note: ") + relPath)
}

func (ns *notesSession) insertMarkdownSnippet(snippet string) {
	cur, ok := ns.currentNotePeek()
	if !ok || (cur.Encrypted && !cur.Unlocked) {
		return
	}
	if ns.edState != nil {
		ns.edState.Insert(snippet)
	}
}

func (ns *notesSession) createNewFolderConfirm() {
	raw := strings.TrimSpace(ns.newFolderDraft.Peek())
	if raw == "" {
		return
	}
	parent := ns.selFolder.Peek()
	target := raw
	if parent != "" && !strings.Contains(raw, "/") {
		target = parent + "/" + raw
	}
	created, err := ns.store.CreateFolder(target)
	if err != nil {
		ns.toast(err.Error())
		return
	}
	ns.showNewFolder.Set(false)
	ns.newFolderDraft.Set("")
	ns.selFolder.Set(created)
	ns.expandFolderAncestors(created)
	ns.folders.Set(ns.store.Folders())
	ns.toast(i18n.T("已创建分类文件夹: ", "Created folder: ") + created)
}

func (ns *notesSession) renameSelectedFolderConfirm() {
	curFolder := ns.selFolder.Peek()
	nextName := strings.TrimSpace(ns.renFolderDraft.Peek())
	if curFolder == "" || nextName == "" {
		return
	}
	updatedFolder, err := ns.store.RenameFolder(curFolder, nextName)
	if err != nil {
		ns.toast(err.Error())
		return
	}
	ns.showRenFolder.Set(false)
	ns.renFolderDraft.Set("")
	ns.selFolder.Set(updatedFolder)
	curActive := ns.activePath.Peek()
	if strings.HasPrefix(curActive, curFolder+"/") {
		curActive = updatedFolder + curActive[len(curFolder):]
	}
	ns.refreshSignalsKeepSelection(curActive)
	if curActive != "" {
		ns.selectNote(curActive)
	}
}

func (ns *notesSession) deleteFolderByPath(folderPath string) {
	if folderPath == "" {
		return
	}
	if err := ns.store.DeleteFolder(folderPath); err != nil {
		ns.toast(err.Error())
		return
	}
	if ns.selFolder.Peek() == folderPath {
		ns.selFolder.Set("")
	}
	ns.showRenFolder.Set(false)
	ns.refreshSignalsKeepSelection(ns.activePath.Peek())
	ns.toast(i18n.T("已删除分类文件夹: ", "Deleted folder: ") + folderPath)
}

func (ns *notesSession) deleteSelectedFolder() {
	ns.deleteFolderByPath(ns.selFolder.Peek())
}

func (ns *notesSession) applyNoteRenameOrMove() {
	if ns.switching {
		return
	}
	cur, ok := ns.currentNotePeek()
	if !ok {
		return
	}
	newTitle := strings.TrimSpace(ns.titleDraft.Peek())
	newFolder := strings.TrimSpace(ns.folderDraft.Peek())
	if newFolder == "/" {
		newFolder = ""
	}
	if newTitle == cur.Title && newFolder == cur.Folder {
		return
	}
	updated, err := ns.store.RenameOrMoveNote(cur.RelPath, newFolder, newTitle)
	if err != nil {
		ns.toast(err.Error())
		return
	}
	if updated.Folder != "" {
		ns.expandFolderAncestors(updated.Folder)
	}
	ns.refreshSignalsKeepSelection(updated.RelPath)
	ns.selectNote(updated.RelPath)
	ns.toast(i18n.T("已保存路径: ", "Saved path: ") + updated.RelPath)
}

func (ns *notesSession) expandFolderAncestors(relFolder string) {
	col := mapsCloneBool(ns.collapsed.Peek())
	parts := strings.Split(relFolder, "/")
	for i := 1; i <= len(parts); i++ {
		delete(col, strings.Join(parts[:i], "/"))
	}
	ns.collapsed.Set(col)
}

func (ns *notesSession) toggleFolderCollapse(relFolder string) {
	col := mapsCloneBool(ns.collapsed.Peek())
	if col[relFolder] {
		delete(col, relFolder)
	} else {
		col[relFolder] = true
	}
	ns.collapsed.Set(col)
}

func (ns *notesSession) confirmEncryptActiveNote() {
	cur, ok := ns.currentNotePeek()
	if !ok {
		return
	}
	pass := ns.encryptPass.Peek()
	if len(pass) == 0 {
		ns.toast(i18n.T("请输入加密密码", "Enter an encryption password"))
		return
	}
	updated, err := ns.store.EncryptNote(cur.RelPath, pass)
	if err != nil {
		ns.toast(err.Error())
		return
	}
	ns.showEncryptBar.Set(false)
	ns.encryptPass.Set("")
	ns.refreshSignalsKeepSelection(updated.RelPath)
	ns.selectNote(updated.RelPath)
	ns.toast(i18n.T("已加密保存笔记: ", "Note encrypted and saved: ") + updated.RelPath)
}

func (ns *notesSession) unlockActiveNote() {
	cur, ok := ns.currentNotePeek()
	if !ok || !cur.Encrypted {
		return
	}
	pass := ns.unlockPass.Peek()
	if pass == "" {
		ns.unlockErr.Set(i18n.T("请输入笔记解锁密码", "Please enter the note password"))
		return
	}
	unlocked, err := ns.store.UnlockNote(cur.RelPath, pass)
	if err != nil {
		ns.unlockErr.Set(i18n.T("密码错误或密文损坏", "Incorrect password or corrupted ciphertext"))
		return
	}
	ns.unlockPass.Set("")
	ns.unlockErr.Set("")
	ns.refreshSignalsKeepSelection(unlocked.RelPath)
	ns.selectNote(unlocked.RelPath)
}

func (ns *notesSession) lockActiveNote() {
	cur, ok := ns.currentNotePeek()
	if !ok || !cur.Encrypted {
		return
	}
	locked, _ := ns.store.LockNote(cur.RelPath)
	ns.refreshSignalsKeepSelection(locked.RelPath)
	ns.selectNote(locked.RelPath)
	ns.toast(i18n.T("笔记已锁定", "Encrypted note locked"))
}

func (ns *notesSession) removeEncryptionFromActiveNote() {
	cur, ok := ns.currentNotePeek()
	if !ok || !cur.Encrypted || !cur.Unlocked {
		return
	}
	plain, err := ns.store.DecryptNoteToPlain(cur.RelPath, "")
	if err != nil {
		ns.toast(err.Error())
		return
	}
	ns.refreshSignalsKeepSelection(plain.RelPath)
	ns.selectNote(plain.RelPath)
	ns.toast(i18n.T("已解除密码保护", "Removed password protection"))
}

func (ns *notesSession) openOSSSettings() {
	if ns.ctx.OpenSettingsSection != nil {
		ns.ctx.OpenSettingsSection("oss")
		return
	}
	if ns.ctx.OpenSettings != nil {
		ns.ctx.OpenSettings()
	}
}

func (ns *notesSession) triggerOSSSync() {
	if ns.cfgStore == nil {
		ns.openOSSSettings()
		ns.toast(i18n.T("请在设置 -> 便签与 OSS 同步中配置同步参数", "Configure OSS parameters in Settings -> Notes & OSS Sync"))
		return
	}
	ossCfg := ns.cfgStore.Get().OSSSync
	if !ossCfg.Enabled {
		ns.openOSSSettings()
		ns.toast(i18n.T("已打开设置 -> 便签与 OSS 同步，请启用并填写 OSS 配置", "Opened Settings -> Notes & OSS Sync; enable and configure OSS"))
		return
	}
	win := desktop.CurrentWindow()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		rep, err := ns.store.SyncWithOSS(ctx, ossCfg)
		notify := func(msg string) {
			if win != nil {
				win.Update(func() {
					ns.refreshSignalsKeepSelection(ns.activePath.Peek())
					ns.toast(msg)
				})
			} else {
				ns.toast(msg)
			}
		}
		if errors.Is(err, store.ErrOSSDriverNotBound) {
			notify(i18n.T("OSS 配置校验通过（预留同步接口已就绪，等待挂载具体对象存储驱动）", "OSS config validated (reserved sync hook ready; awaiting concrete OSS transport driver)"))
			return
		}
		if err != nil {
			notify(i18n.T("OSS 同步失败: ", "OSS sync failed: ") + err.Error())
			return
		}
		notify(fmt.Sprintf(i18n.T("OSS 同步完成: 上传 %d / 下载 %d", "OSS sync done: +%d up / +%d down"), rep.UploadedFiles, rep.DownloadedFiles))
	}()
}

func (ns *notesSession) exportNoteByPath(relPath string) {
	cur, ok := ns.store.GetNote(relPath)
	if !ok || (cur.Encrypted && !cur.Unlocked) {
		return
	}
	win := desktop.CurrentWindow()
	defaultName := cur.Title + ".md"
	content := cur.Content
	if relPath == ns.activePath.Peek() {
		content = ns.buf.String()
	}
	go func() {
		outPath, err := desktop.Dialog.Save(desktop.SaveDialogOptions{
			Parent:      win,
			DefaultPath: defaultName,
		})
		if err != nil || outPath == "" {
			return
		}
		if wErr := store.WriteFileAtomic(outPath, []byte(content)); wErr != nil {
			if win != nil {
				win.Update(func() { ns.toast(i18n.T("导出失败: ", "Export failed: ") + wErr.Error()) })
			}
			return
		}
		if win != nil {
			win.Update(func() { ns.toast(i18n.T("已导出至 ", "Exported to ") + outPath) })
		}
	}()
}

func (ns *notesSession) exportToFile() {
	ns.exportNoteByPath(ns.activePath.Peek())
}

func (ns *notesSession) importFromFile() {
	win := desktop.CurrentWindow()
	folder := ns.selFolder.Peek()
	go func() {
		paths, err := desktop.Dialog.Open(desktop.OpenDialogOptions{Parent: win, Title: "Import Markdown File"})
		if err != nil || len(paths) == 0 {
			return
		}
		data, err := os.ReadFile(paths[0])
		if err != nil {
			return
		}
		base := strings.TrimSuffix(path.Base(strings.ReplaceAll(paths[0], `\`, `/`)), ".md")
		if win != nil {
			win.Update(func() {
				created, cErr := ns.store.CreateNote(folder, base, string(data))
				if cErr == nil {
					ns.refreshSignalsKeepSelection(created.RelPath)
					ns.selectNote(created.RelPath)
				}
			})
		}
	}()
}

func (ns *notesSession) openNotesDirectory() {
	if dir := ns.store.RootDir(); dir != "" {
		_ = desktop.Shell.OpenPath(dir)
	}
}

func (ns *notesSession) rescanFromDisk() {
	ns.store.Flush()
	ns.store.Rescan()
	cur := ns.activePath.Peek()
	ns.refreshSignalsKeepSelection(cur)
	if cur != "" {
		ns.selectNote(cur)
	}
	ns.toast(i18n.T("已刷新笔记列表", "Refreshed notes list"))
}

func (ns *notesSession) toast(msg string) {
	if ns.ctx.Toast != nil && msg != "" {
		ns.ctx.Toast(msg)
	}
}

func (ns *notesSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "new-note", Title: i18n.T("新建 Markdown 笔记", "New Markdown Note"), Shortcut: "CmdOrCtrl+N", Run: ns.createNewNote},
		{ID: "new-folder", Title: i18n.T("新建分类文件夹", "New Category Folder"), Run: func() { ns.showNewFolder.Set(true) }},
		{ID: "duplicate-note", Title: i18n.T("复制当前笔记副本", "Duplicate Active Note"), Run: ns.duplicateCurrentNote},
		{ID: "rescan", Title: i18n.T("从磁盘重新扫描 .md 目录", "Rescan Native .md Folder"), Run: ns.rescanFromDisk},
		{ID: "open-dir", Title: i18n.T("在文件管理器打开笔记目录", "Reveal Notes Folder in File Manager"), Run: ns.openNotesDirectory},
		{ID: "oss-sync", Title: i18n.T("执行 OSS 笔记同步", "Trigger OSS Notes Sync"), Run: ns.triggerOSSSync},
		{ID: "oss-settings", Title: i18n.T("打开 OSS 同步设置", "Open OSS Sync Settings"), Run: ns.openOSSSettings},
		{ID: "export", Title: i18n.T("另存导出当前笔记…", "Export Active Note…"), Run: ns.exportToFile},
		{ID: "import", Title: i18n.T("从外部文件导入笔记…", "Import External Markdown File…"), Run: ns.importFromFile},
		{ID: "copy-note", Title: i18n.T("复制当前笔记全文", "Copy Active Note Content"), Run: func() {
			cur, ok := ns.currentNotePeek()
			if ok && (!cur.Encrypted || cur.Unlocked) {
				if ns.ctx.CopyText != nil {
					ns.ctx.CopyText(ns.buf.String())
				}
				ns.toast(i18n.T("已复制笔记全文", "Copied note content"))
			}
		}},
	}
}

func (ns *notesSession) Render() {
	ui.Shortcut(ui.Cmd, ui.KeyN, ns.createNewNote)
	ui.Shortcut(ui.Cmd, ui.KeyS, func() {
		ns.store.Flush()
		ns.toast(i18n.T("已保存", "Saved"))
	})
	uikit.WatchChange(ns.folderDraft, func(_ string) {
		ns.applyNoteRenameOrMove()
	})

	ui.Row().Style(uikit.PageFill, s.Direction(s.Horizontal), s.Gap(0)).Children(func() {
		ns.renderLeftFileTree()
		uikit.VDivider()
		ns.renderRightWorkspace()
	})
}

func (ns *notesSession) renderLeftFileTree() {
	ui.Column().Style(
		s.Width(252),
		s.Height(s.Fill),
		s.NoShrink(true),
		s.Background(s.Palette.Surface),
		s.Gap(0),
	).Children(func() {
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Padding(8, 8),
			s.Gap(4),
			s.Align(s.Center),
			s.Width(s.Fill),
		).Children(func() {
			uikit.PrimaryButtonSM(i18n.TFunc("+ 笔记", "+ Note"), ns.createNewNote)
			uikit.SecondaryButtonSM(i18n.TFunc("+ 分类", "+ Folder"), func() {
				ns.showNewFolder.Set(!ns.showNewFolder.Peek())
			})
			ui.Spacer()
			uikit.IconButton(uikit.IconRefresh, i18n.T("刷新目录", "Rescan"), nil, ns.rescanFromDisk)
			uikit.IconButton(uikit.IconFolderOp, i18n.T("打开本地目录", "Open Folder"), nil, ns.openNotesDirectory)
		})

		ui.Show(ns.showNewFolder.Get, func() {
			ui.Column().Style(s.Padding(4, 8, 8, 8), s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.TextInput(ns.newFolderDraft).
					Placeholder(i18n.TFunc("分类名称 (如 工作/项目)…", "Folder name (e.g. Work)…")).
					OnSubmit(ns.createNewFolderConfirm).
					Label("New folder name").
					Style(uikit.SquareInput, s.Width(s.Fill), s.FontSize(12))
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4)).Children(func() {
					uikit.PrimaryButtonSM(i18n.TFunc("创建", "Create"), ns.createNewFolderConfirm)
					uikit.SecondaryButtonSM(i18n.TFunc("取消", "Cancel"), func() {
						ns.showNewFolder.Set(false)
						ns.newFolderDraft.Set("")
					})
				})
			})
		})

		ui.Dynamic(func() {
			selF := ns.selFolder.Get()
			if selF == "" {
				return
			}
			ui.Column().Style(s.Padding(2, 8, 6, 8), s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(4), s.Width(s.Fill)).Children(func() {
					ui.Text(selF).Style(s.FontSize(11), s.TextColor(s.Palette.Accent), s.FontWeight(s.Semibold), s.Grow(1), s.SingleLine(true))
					uikit.SecondaryButtonSM(i18n.TFunc("改名", "Rename"), func() {
						ns.renFolderDraft.Set(path.Base(selF))
						ns.showRenFolder.Set(!ns.showRenFolder.Peek())
					})
					uikit.DangerButtonSM(i18n.TFunc("删空目录", "Del Dir"), ns.deleteSelectedFolder)
				})
				if ns.showRenFolder.Get() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Width(s.Fill)).Children(func() {
						ui.TextInput(ns.renFolderDraft).
							OnSubmit(ns.renameSelectedFolderConfirm).
							Label("Rename folder").
							Style(uikit.SquareInput, s.Grow(1), s.FontSize(12))
						uikit.PrimaryButtonSM(i18n.TFunc("确定", "OK"), ns.renameSelectedFolderConfirm)
					})
				}
			})
		})

		ui.Divider()

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Padding(6, 6)).Children(func() {
			ui.Dynamic(func() {
				filter := ""
				if ns.ctx.SubInput != nil {
					filter = strings.ToLower(strings.TrimSpace(ns.ctx.SubInput.Get()))
				}
				folders := ns.folders.Get()
				notes := ns.notes.Get()
				collapsed := ns.collapsed.Get()
				selFolder := ns.selFolder.Get()
				activeRel := ns.activePath.Get()

				notesByFolder := map[string][]store.NoteItem{}
				for _, n := range notes {
					if filter != "" {
						hay := strings.ToLower(n.RelPath + " " + n.Title)
						if (!n.Encrypted || n.Unlocked) && !strings.Contains(hay, filter) && !strings.Contains(strings.ToLower(n.Content), filter) {
							continue
						} else if n.Encrypted && !n.Unlocked && !strings.Contains(hay, filter) {
							continue
						}
					}
					notesByFolder[n.Folder] = append(notesByFolder[n.Folder], n)
				}

				ns.renderFolderRow("", i18n.T("/ 根目录", "/ Root"), 0, len(notesByFolder[""]), false, selFolder == "")

				for _, f := range folders {
					if filter == "" && isAncestorCollapsed(f, collapsed) {
						continue
					}
					depth := strings.Count(f, "/")
					isCol := filter == "" && collapsed[f]
					fCopy := f
					ns.renderFolderRow(fCopy, path.Base(fCopy), depth, len(notesByFolder[fCopy]), isCol, selFolder == fCopy)
					if !isCol {
						for _, item := range notesByFolder[fCopy] {
							ns.renderNoteTreeRow(item, depth+1, item.RelPath == activeRel)
						}
					}
				}

				for _, item := range notesByFolder[""] {
					ns.renderNoteTreeRow(item, 0, item.RelPath == activeRel)
				}
			})
		})
	})
}

func isAncestorCollapsed(relFolder string, collapsed map[string]bool) bool {
	parts := strings.Split(relFolder, "/")
	for i := 1; i < len(parts); i++ {
		anc := strings.Join(parts[:i], "/")
		if collapsed[anc] {
			return true
		}
	}
	return false
}

func (ns *notesSession) renderFolderRow(relFolder, label string, depth, count int, isCollapsed, isSelected bool) {
	indent := 8 + depth*14
	bg := s.Transparent
	fg := s.Palette.Text
	cntCol := s.Palette.TextMuted
	if isSelected {
		bg = s.Palette.SurfaceHover
		fg = s.Palette.Accent
		cntCol = s.Palette.Accent
	}
	arrow := "▾"
	if isCollapsed {
		arrow = "▸"
	}
	if relFolder == "" {
		arrow = "·"
	}
	ic := uikit.IconFolderOp
	if isCollapsed {
		ic = uikit.IconFolder
	}

	relCopy := relFolder
	btn := ui.ButtonBase().
		Label(label).
		Style(uikit.SquareControl, s.Width(s.Fill)).
		OnClick(func() {
			ns.selFolder.Set(relCopy)
			ns.showRenFolder.Set(false)
			if relCopy != "" {
				ns.toggleFolderCollapse(relCopy)
			}
		}).
		Children(func() {
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Width(s.Fill),
				s.Height(28),
				s.Padding(0, 8, 0, float32(indent)),
				s.Gap(6),
				s.Align(s.Center),
				s.Radius(0),
				s.Background(bg),
				s.Hover(s.Background(s.Palette.SurfaceHover)),
			).Children(func() {
				ui.Text(arrow).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Width(10))
				ui.Icon(ic).Style(s.Width(13), s.Height(13), s.TextColor(fg), s.NoShrink(true))
				ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(fg), s.Grow(1), s.SingleLine(true))
				ui.Text(fmt.Sprintf("%d", count)).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(cntCol), s.NoShrink(true))
			})
		})

	btn.ContextMenu(func(m *ui.Menu) {
		uikit.StyleMenu(m)
		m.Item(i18n.T("在此分类新建笔记", "New Note in Folder")).OnClick(func() {
			ns.selFolder.Set(relCopy)
			ns.createNewNoteInFolder(relCopy)
		})
		m.Item(i18n.T("新建子分类…", "New Subfolder…")).OnClick(func() {
			ns.selFolder.Set(relCopy)
			ns.showNewFolder.Set(true)
		})
		if relCopy != "" {
			m.Item(i18n.T("重命名分类…", "Rename Folder…")).OnClick(func() {
				ns.selFolder.Set(relCopy)
				ns.renFolderDraft.Set(path.Base(relCopy))
				ns.showRenFolder.Set(true)
			})
			m.Separator()
			m.Item(i18n.T("删除空分类目录", "Delete Empty Folder")).Danger().Disabled(count > 0).OnClick(func() {
				ns.deleteFolderByPath(relCopy)
			})
		}
	})
}

func (ns *notesSession) renderNoteTreeRow(item store.NoteItem, depth int, isActive bool) {
	indent := 14 + depth*14
	bg := s.Transparent
	fg := s.Palette.Text
	subCol := s.Palette.TextMuted
	hoverBg := s.Palette.SurfaceHover
	if isActive {
		bg = s.Palette.Accent
		fg = s.Palette.AccentText
		subCol = s.Palette.AccentText
		hoverBg = s.Palette.Accent
	}

	ic := uikit.IconNote
	suffix := ".md"
	if item.Encrypted {
		suffix = ".enc"
		if item.Unlocked {
			ic = uikit.IconUnlock
		} else {
			ic = uikit.IconLock
		}
	}

	itCopy := item
	btn := ui.ButtonBase().
		Label(itCopy.Title).
		Style(uikit.SquareControl, s.Width(s.Fill)).
		OnClick(func() {
			ns.selectNote(itCopy.RelPath)
		}).
		Children(func() {
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Width(s.Fill),
				s.Height(28),
				s.Padding(0, 8, 0, float32(indent)),
				s.Gap(6),
				s.Align(s.Center),
				s.Radius(0),
				s.Background(bg),
				s.Hover(s.Background(hoverBg)),
			).Children(func() {
				ui.Icon(ic).Style(s.Width(12.5), s.Height(12.5), s.TextColor(fg), s.NoShrink(true))
				ui.Text(itCopy.Title).Style(s.FontSize(12.5), s.TextColor(fg), s.Grow(1), s.SingleLine(true))
				ui.Text(suffix).Style(s.Font("monospace"), s.FontSize(10), s.TextColor(subCol))
			})
		})

	btn.ContextMenu(func(m *ui.Menu) {
		uikit.StyleMenu(m)
		canRead := !itCopy.Encrypted || itCopy.Unlocked
		m.Item(i18n.T("复制笔记全文", "Copy Note Content")).Disabled(!canRead).OnClick(func() {
			body := itCopy.Content
			if itCopy.RelPath == ns.activePath.Peek() {
				body = ns.buf.String()
			}
			if ns.ctx.CopyText != nil {
				ns.ctx.CopyText(body)
			}
			ns.toast(i18n.T("已复制笔记全文", "Copied note content"))
		})
		m.Item(i18n.T("创建笔记副本", "Duplicate Note")).Disabled(!canRead).OnClick(func() {
			ns.duplicateNoteByPath(itCopy.RelPath)
		})
		m.Item(i18n.T("另存导出 .md…", "Export as .md…")).Disabled(!canRead).OnClick(func() {
			ns.exportNoteByPath(itCopy.RelPath)
		})
		m.Separator()
		m.Item(i18n.T("删除此笔记", "Delete Note")).Danger().OnClick(func() {
			ns.deleteNoteByPath(itCopy.RelPath)
		})
	})
}

func (ns *notesSession) renderRightWorkspace() {
	ui.Column().Style(s.Grow(1), s.Width(0), s.Height(s.Fill), s.Gap(0)).Children(func() {
		// Row 1: Primary document & encryption/sync toolbar
		ui.Row().Style(uikit.ToolbarRow, s.Background(s.Palette.Surface), s.Wrap(false)).Children(func() {
			ui.TextInput(ns.titleDraft).
				Placeholder(i18n.TFunc("笔记文件名…", "Note filename…")).
				OnSubmit(ns.applyNoteRenameOrMove).
				Label("Note filename").
				Style(uikit.SquareInput, s.Width(164), s.FontSize(12.5))

			ui.Dynamic(func() {
				folders := ns.folders.Get()
				vals := make([]string, 0, len(folders)+1)
				vals = append(vals, "")
				vals = append(vals, folders...)
				ui.SelectNamed(ns.folderDraft, vals, func(v string) string {
					if v == "" {
						return i18n.T("/ (根目录)", "/ (Root)")
					}
					return v
				}).Label("Category folder").Style(uikit.SquareControl, s.Width(136))
			})

			uikit.SecondaryButtonSM(i18n.TFunc("重命名", "Save Name"), ns.applyNoteRenameOrMove)

			ui.Dynamic(func() {
				_ = ns.notes.Get()
				rel := ns.activePath.Get()
				cur, ok := ns.store.GetNote(rel)
				if !ok {
					return
				}
				if !cur.Encrypted {
					uikit.SecondaryButtonSM(i18n.TFunc("加密存储", "Encrypt"), func() {
						ns.showEncryptBar.Set(!ns.showEncryptBar.Peek())
					})
				} else if cur.Unlocked {
					uikit.SecondaryButtonSM(i18n.TFunc("锁定", "Lock"), ns.lockActiveNote)
					uikit.SecondaryButtonSM(i18n.TFunc("解除加密", "Decrypt"), ns.removeEncryptionFromActiveNote)
				}
			})

			ui.Spacer()

			ui.DynamicOn(i18n.LangSignal.Get, func(lang string) {
				if lang == "en-US" {
					ui.Segmented(ns.viewMode, "Edit", "Split", "Preview").Label("Note view mode").Style(uikit.SquareControl)
				} else {
					ui.Segmented(ns.viewMode, "编辑", "分栏", "预览").Label("Note view mode").Style(uikit.SquareControl)
				}
			})

			uikit.SecondaryButtonSM(i18n.TFunc("OSS 同步", "OSS Sync"), ns.triggerOSSSync)

			ui.Dynamic(func() {
				if !ns.confirmDelNote.Get() {
					uikit.DangerButtonSM(i18n.TFunc("删除", "Delete"), func() {
						if ns.activePath.Peek() != "" {
							ns.confirmDelNote.Set(true)
						}
					})
				} else {
					uikit.DangerButtonSM(i18n.TFunc("确认删除", "Confirm"), func() {
						ns.deleteNoteByPath(ns.activePath.Peek())
					})
					uikit.SecondaryButtonSM(i18n.TFunc("取消", "Cancel"), func() {
						ns.confirmDelNote.Set(false)
					})
				}
			})
		})

		// Optional AES-256-GCM Encryption Password Bar
		ui.Show(ns.showEncryptBar.Get, func() {
			ui.Divider()
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Padding(6, 12),
				s.Gap(8),
				s.Align(s.Center),
				s.Width(s.Fill),
				s.Background(s.Palette.Surface),
			).Children(func() {
				ui.Icon(uikit.IconLock).Style(s.Width(14), s.Height(14), s.TextColor(s.Palette.Accent))
				ui.Text(i18n.TFunc("AES-256-GCM 笔记加密密码:", "AES-256-GCM Password:")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
				ui.Dynamic(func() {
					show := ns.showEncryptPass.Get()
					inp := ui.TextInput(ns.encryptPass).
						Placeholder(i18n.TFunc("设置该篇笔记的独立解锁密码…", "Set password for this note…")).
						OnSubmit(ns.confirmEncryptActiveNote)
					if !show {
						inp.Password(true)
					}
					inp.Label("Encryption password").Style(uikit.SquareInput, s.Grow(1))
				})
				uikit.SecondaryButtonSM(func() string {
					if ns.showEncryptPass.Get() {
						return i18n.T("隐藏", "Hide")
					}
					return i18n.T("显示", "Show")
				}, func() {
					ns.showEncryptPass.Set(!ns.showEncryptPass.Peek())
				})
				uikit.PrimaryButtonSM(i18n.TFunc("确认加密", "Encrypt Note"), ns.confirmEncryptActiveNote)
				uikit.SecondaryButtonSM(i18n.TFunc("取消", "Cancel"), func() {
					ns.showEncryptBar.Set(false)
					ns.encryptPass.Set("")
				})
			})
		})

		// Row 2: Compact Markdown Quick-Insert Bar (shown in Edit & Split modes when unlocked)
		ui.Dynamic(func() {
			_ = ns.notes.Get()
			rel := ns.activePath.Get()
			mode := ns.viewMode.Get()
			cur, ok := ns.store.GetNote(rel)
			if !ok || mode == 2 || (cur.Encrypted && !cur.Unlocked) {
				return
			}
			ui.Divider()
			ui.Row().Style(
				s.Direction(s.Horizontal),
				s.Padding(4, 12),
				s.Gap(6),
				s.Align(s.Center),
				s.Width(s.Fill),
				s.Background(s.Palette.Background),
			).Children(func() {
				ui.Text("MD").Style(s.Font("monospace"), s.FontSize(10.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.TextMuted))
				for _, ins := range []struct {
					labelZH string
					labelEN string
					tipZH   string
					tipEN   string
					snippet string
				}{
					{"# H1", "# H1", "插入一级标题", "Insert Heading 1", "\n# "},
					{"## H2", "## H2", "插入二级标题", "Insert Heading 2", "\n## "},
					{"**粗体**", "**Bold**", "插入加粗标记", "Insert Bold", "****"},
					{"`代码`", "`Code`", "插入行内代码", "Insert Inline Code", "``"},
					{"``` 代码块", "``` Code Block", "插入多行围栏代码块", "Insert Fenced Code Block", "\n```\n\n```\n"},
					{"- [ ] 待办", "- [ ] Task", "插入待办复选框", "Insert Task Item", "\n- [ ] "},
					{"> 引用", "> Quote", "插入引用块", "Insert Blockquote", "\n> "},
					{"表格", "Table", "插入 Markdown 表格模板", "Insert Markdown Table", "\n| 列 1 | 列 2 | 列 3 |\n| --- | --- | --- |\n| 内容 | 内容 | 内容 |\n"},
				} {
					insCopy := ins
					uikit.ChipButton(
						i18n.T(insCopy.labelZH, insCopy.labelEN),
						i18n.T(insCopy.tipZH, insCopy.tipEN),
						false,
						func() { ns.insertMarkdownSnippet(insCopy.snippet) },
					)
				}
				ui.Spacer()
				uikit.ChipButton(i18n.T("复制全文", "Copy All"), i18n.T("复制当前 Markdown 源码", "Copy Markdown source"), false, func() {
					if ns.ctx.CopyText != nil {
						ns.ctx.CopyText(ns.buf.String())
					}
					ns.toast(i18n.T("已复制笔记全文", "Copied note content"))
				})
			})
		})

		ui.Divider()

		// Main Editor / Split / Preview Body
		ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.Height(0)).Children(func() {
			ui.Dynamic(func() {
				_ = ns.notes.Get()
				rel := ns.activePath.Get()
				mode := ns.viewMode.Get()
				cur, ok := ns.store.GetNote(rel)
				if !ok {
					ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Center), s.Justify(s.Center), s.Gap(8)).Children(func() {
						ui.Text(i18n.T("暂无笔记，点击左上角“+ 笔记”新建第一篇 Markdown 笔记", "No notes yet. Click '+ Note' to create your first Markdown note.")).
							Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
					})
					return
				}
				if cur.Encrypted && !cur.Unlocked {
					ns.renderLockedNoteScreen(cur)
					return
				}
				switch mode {
				case 0:
					code.View(ns.edState).AutoFocus().Style(s.Width(s.Fill), s.Height(s.Fill))
				case 1:
					ui.SplitPercent(ns.splitRatio,
						func() {
							code.View(ns.edState).AutoFocus().Style(s.Width(s.Fill), s.Height(s.Fill))
						},
						func() {
							ui.ScrollView().Style(
								s.Width(s.Fill),
								s.Height(s.Fill),
								s.Padding(14, 18),
								s.Background(s.Palette.Surface),
								s.BorderWidth(0, 0, 0, 1),
								s.BorderColor(s.Palette.Border),
							).Children(func() {
								ui.Dynamic(func() {
									markdown.RenderView(ns.mdText.Get(), markdown.ViewOptions{
										Chromeless: true,
										OnLinkClick: func(url, _ string) {
											if strings.TrimSpace(url) != "" {
												_ = desktop.Shell.OpenExternal(url)
											}
										},
										OnToggleTask: func(sourceLine int, _ bool) {
											if updated, ok := markdown.ToggleTaskLine(ns.buf.String(), sourceLine); ok && updated != ns.buf.String() {
												ns.buf.Set(updated)
											}
										},
									})
								})
							})
						},
					).Style(s.Width(s.Fill), s.Height(s.Fill))
				default:
					ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(16, 22), s.Background(s.Palette.Surface)).Children(func() {
						ui.Dynamic(func() {
							markdown.RenderView(ns.mdText.Get(), markdown.ViewOptions{
								Chromeless: true,
								OnLinkClick: func(url, _ string) {
									if strings.TrimSpace(url) != "" {
										_ = desktop.Shell.OpenExternal(url)
									}
								},
								OnToggleTask: func(sourceLine int, _ bool) {
									if updated, ok := markdown.ToggleTaskLine(ns.buf.String(), sourceLine); ok && updated != ns.buf.String() {
										ns.buf.Set(updated)
									}
								},
							})
						})
					})
				}
			})
		})

		ui.Divider()

		// Bottom Status Bar
		ui.Row().Style(
			s.Direction(s.Horizontal),
			s.Height(28),
			s.Padding(0, 12),
			s.Gap(12),
			s.Align(s.Center),
			s.Width(s.Fill),
			s.Background(s.Palette.Surface),
		).Children(func() {
			ui.Text(func() string {
				_ = ns.notes.Get()
				rel := ns.activePath.Get()
				cur, ok := ns.store.GetNote(rel)
				if !ok {
					return ""
				}
				modeTag := i18n.T("原生 Markdown (.md)", "Native Markdown (.md)")
				if cur.Encrypted {
					if cur.Unlocked {
						modeTag = i18n.T("AES-256-GCM 加密存储 (已解锁)", "AES-256-GCM Encrypted (Unlocked)")
					} else {
						modeTag = i18n.T("AES-256-GCM 加密存储 (已锁定)", "AES-256-GCM Encrypted (Locked)")
					}
				}
				return fmt.Sprintf("%s  ·  %s", cur.RelPath, modeTag)
			}).Style(s.FontSize(11), s.TextColor(s.Palette.Accent), s.Font("monospace"), s.SingleLine(true))

			ui.Spacer()

			ui.Text(func() string {
				txt := ns.mdText.Get()
				lines := 0
				if txt != "" {
					lines = strings.Count(txt, "\n") + 1
				}
				words := len(strings.Fields(txt))
				chars := len([]rune(txt))
				if i18n.IsZH() {
					return fmt.Sprintf("无符号自动补全  ·  %d 行  ·  %d 词  ·  %d 字符", lines, words, chars)
				}
				return fmt.Sprintf("Auto-Pair OFF  ·  %d lines  ·  %d words  ·  %d chars", lines, words, chars)
			}).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Font("monospace"), s.SingleLine(true))
		})
	})
}

func (ns *notesSession) renderLockedNoteScreen(cur store.NoteItem) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Padding(24),
	).Children(func() {
		ui.Column().Style(
			uikit.CardBox,
			s.Width(430),
			s.Padding(24),
			s.Gap(12),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Icon(uikit.IconLock).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.Accent))
				ui.Text(i18n.TFunc("加密保护笔记", "Encrypted Markdown Note")).Style(s.FontSize(15), s.FontWeight(s.Bold))
			})
			ui.Text(cur.RelPath).Style(s.Font("monospace"), s.FontSize(12), s.TextColor(s.Palette.TextMuted), s.SingleLine(true))
			ui.Text(i18n.TFunc(
				"该笔记以 AES-256-GCM + PBKDF2-SHA256 密文形式存储于本地磁盘，输入密码即可解锁编辑。",
				"This note is encrypted at rest on disk using AES-256-GCM + PBKDF2-SHA256. Enter password to unlock.",
			)).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))

			ui.TextInput(ns.unlockPass).
				Password(true).
				Placeholder(i18n.TFunc("输入解锁密码…", "Enter note password…")).
				OnSubmit(ns.unlockActiveNote).
				AutoFocus().
				Label("Unlock password").
				Style(uikit.SquareInput, s.Width(s.Fill))

			ui.Dynamic(func() {
				if errMsg := ns.unlockErr.Get(); errMsg != "" {
					ui.Text(errMsg).Style(s.FontSize(12), s.TextColor(s.Palette.Danger))
				}
			})

			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8)).Children(func() {
				uikit.PrimaryButton(i18n.TFunc("解锁笔记", "Unlock Note"), ns.unlockActiveNote)
			})
		})
	})
}

func mapsCloneBool(in map[string]bool) map[string]bool {
	out := make(map[string]bool, len(in))
	for k, v := range in {
		if v {
			out[k] = true
		}
	}
	return out
}
