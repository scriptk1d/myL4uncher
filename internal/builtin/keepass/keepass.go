package keepass

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/scriptk1d/myL4uncher/internal/core"
	"github.com/scriptk1d/myL4uncher/internal/i18n"
	"github.com/scriptk1d/myL4uncher/internal/search"
	"github.com/scriptk1d/myL4uncher/internal/store"
	"github.com/scriptk1d/myL4uncher/internal/uikit"
	kp "github.com/scriptk1d/myL4uncher/pkg/keepass"
	"github.com/scriptk1d/myL4uncher/pkg/totp"
	"github.com/scriptk1d/nothing/button"
	"github.com/scriptk1d/nothing/components"
	"github.com/scriptk1d/nothing/desktop"
	"github.com/scriptk1d/nothing/dialog"
	s "github.com/scriptk1d/nothing/style"
	"github.com/scriptk1d/nothing/ui"
)

type unlockedVault struct {
	path     string
	creds    kp.Credentials
	saveOpts kp.SaveOptions
	db       *kp.Database
	dirty    bool
}

type entryBaseline struct {
	id    string
	title string
	group string
	user  string
	pass  string
	url   string
	otp   string
	notes string
}

// Provider manages mounted KeePass (.kdbx) password vaults, exposes Omni-Bar entry quick-copy when unlocked,
// and hosts the 3-column KeePass Vault Manager window.
type Provider struct {
	cfgStore *store.ConfigStore

	mu    sync.RWMutex
	vault *unlockedVault
}

// NewProvider initializes the KeePass built-in provider.
func NewProvider(cfgStore *store.ConfigStore) *Provider {
	return &Provider{cfgStore: cfgStore}
}

// Manifest declares the KeePass Vault Manager feature and .kdbx file trigger.
func (p *Provider) Manifest() core.ToolManifest {
	return core.ToolManifest{
		ID:            "keepass",
		Name:          "KeePass Vault",
		NameZH:        "KeePass 密码库",
		Description:   "Open and manage KeePass (.kdbx) password vaults with keyfile unlock and live 2FA codes",
		DescriptionZH: "打开与管理 KeePass (.kdbx) 密码库，支持密钥文件解锁、分组整理与实时两步验证码",
		Icon:          uikit.IconShield,
		Features: []core.FeatureSpec{
			{
				Code:       "keepass.vault",
				Title:      "KeePass Vault Manager (.kdbx)",
				TitleZH:    "KeePass 密码库管理器 (.kdbx)",
				Subtitle:   "Open or create KDBX 3.1/4.x databases, manage groups & entries, and copy passwords/TOTP",
				SubtitleZH: "打开或新建 .kdbx 密码库，管理分组树与账号密码条目，一键复制密码与 TOTP 验证码",
				Keywords:   []string{"keepass", "keepassxc", "kdbx", "vault", "password manager", "totp", "2fa", "otp", "密码库", "密码管理", "动态口令"},
				Mode:       core.ModeWindow,
				SuperPanel: true,
				Triggers: []core.TriggerRule{
					{Kind: core.TriggerKeyword, Keyword: "keepass"},
					{Kind: core.TriggerKeyword, Keyword: "kdbx"},
					{Kind: core.TriggerKeyword, Keyword: "vault"},
					{Kind: core.TriggerFiles, Extensions: []string{".kdbx"}, MaxLen: 1, Priority: 85},
				},
			},
		},
	}
}

// DynamicCandidates searches unlocked KeePass entries directly from the Omni-Bar.
func (p *Provider) DynamicCandidates(query string, _ core.Payload) []core.Candidate {
	q := strings.TrimSpace(query)
	if len([]rune(q)) < 2 {
		return nil
	}
	p.mu.RLock()
	v := p.vault
	if v == nil || v.db == nil {
		p.mu.RUnlock()
		return nil
	}

	type snapEntry struct {
		id      string
		group   string
		title   string
		user    string
		pass    string
		urlStr  string
		otpSeed string
	}
	var entries []snapEntry
	v.db.WalkEntries(func(groupPath string, e *kp.Entry) bool {
		entries = append(entries, snapEntry{
			id:      e.UUID.String(),
			group:   groupPath,
			title:   e.Title(),
			user:    e.Username(),
			pass:    e.Password(),
			urlStr:  e.URL(),
			otpSeed: e.TOTPSecret(),
		})
		return true
	})
	p.mu.RUnlock()

	zh := i18n.PeekZH()
	badge := "KeePass"
	if zh {
		badge = "KeePass 条目"
	}

	var out []core.Candidate
	for _, it := range entries {
		tgt := search.NewTarget("kp:"+it.id, it.title, it.user, []string{it.group, it.urlStr, "keepass"}, 12)
		sc, ok := search.Score(tgt, q)
		if !ok {
			continue
		}
		itCopy := it
		sub := itCopy.user
		if itCopy.group != "" {
			if sub != "" {
				sub = itCopy.group + "  ·  " + sub
			} else {
				sub = itCopy.group
			}
		}
		if sub == "" {
			sub = i18n.T("按 Enter 复制密码，Ctrl+K 复制账号或 TOTP", "Enter to copy password, Ctrl+K for username / TOTP")
		}
		out = append(out, core.Candidate{
			ID:          "kp-entry:" + itCopy.id,
			FeatureCode: "keepass.vault",
			ToolID:      "keepass",
			Title:       itCopy.title,
			Subtitle:    sub,
			Badge:       badge,
			Score:       sc,
			Icon:        uikit.IconKey,
			Mode:        core.ModeInstantAction,
			Activate: func(host core.HostContext) {
				if host.CopyText != nil && itCopy.pass != "" {
					host.CopyText(itCopy.pass)
				}
				if host.Toast != nil {
					host.Toast(i18n.T("已复制 KeePass 密码: ", "Copied KeePass password: ") + itCopy.title)
				}
				if host.HideLauncher != nil {
					host.HideLauncher()
				}
			},
			SecondaryActions: func(host core.HostContext) []core.ActionItem {
				var acts []core.ActionItem
				if itCopy.pass != "" {
					acts = append(acts, core.ActionItem{
						ID:    "copy-pass",
						Title: i18n.T("复制密码", "Copy Password"),
						Run: func() {
							if host.CopyText != nil {
								host.CopyText(itCopy.pass)
							}
							if host.HideLauncher != nil {
								host.HideLauncher()
							}
						},
					})
				}
				if itCopy.user != "" {
					acts = append(acts, core.ActionItem{
						ID:     "copy-user",
						Title:  i18n.T("复制用户名", "Copy Username"),
						Detail: itCopy.user,
						Run: func() {
							if host.CopyText != nil {
								host.CopyText(itCopy.user)
							}
							if host.HideLauncher != nil {
								host.HideLauncher()
							}
						},
					})
				}
				if itCopy.otpSeed != "" {
					acts = append(acts, core.ActionItem{
						ID:    "copy-otp",
						Title: i18n.T("复制当前 TOTP 动态验证码", "Copy Current TOTP Code"),
						Run: func() {
							if code, _, err := totp.GenerateNow(itCopy.otpSeed); err == nil {
								if host.CopyText != nil {
									host.CopyText(code)
								}
								if host.Toast != nil {
									host.Toast("TOTP: " + code)
								}
							}
							if host.HideLauncher != nil {
								host.HideLauncher()
							}
						},
					})
				}
				if itCopy.urlStr != "" {
					acts = append(acts, core.ActionItem{
						ID:     "open-url",
						Title:  i18n.T("在浏览器打开网址", "Open URL in Browser"),
						Detail: itCopy.urlStr,
						Run: func() {
							if host.HideLauncher != nil {
								host.HideLauncher()
							}
							_ = desktop.Shell.OpenExternal(itCopy.urlStr)
						},
					})
				}
				acts = append(acts, core.ActionItem{
					ID:    "open-vault",
					Title: i18n.T("打开 KeePass 密码库窗口", "Open KeePass Vault Window"),
					Run: func() {
						if host.OpenDetached != nil {
							host.OpenDetached("keepass.vault", core.Payload{})
						}
					},
				})
				return acts
			},
		})
	}
	return out
}

// ExecuteInstant is unused for KeePass.
func (p *Provider) ExecuteInstant(string, string, core.Payload, core.HostContext) bool { return false }

// OpenSession opens the KeePass Vault Manager window session.
func (p *Provider) OpenSession(ctx core.SessionContext) core.ToolSession {
	return newKeePassSession(p, ctx)
}

type keepassSession struct {
	prov *Provider
	ctx  core.SessionContext

	unlockedSig    *ui.Signal[bool]
	vaultRev       *ui.Signal[uint64]
	dirtySig       *ui.Signal[bool]
	editorDirtySig *ui.Signal[bool]
	authBusy       *ui.Signal[bool]
	saveBusy       *ui.Signal[bool]
	confirmCtrl    *uikit.ConfirmController

	// Unlock and create form signals
	panelMode    *ui.Signal[int] // 0: Open .kdbx, 1: Create new .kdbx
	dbPathSig    *ui.Signal[string]
	keyFileSig   *ui.Signal[string]
	masterPass   *ui.Signal[string]
	showAuthPass *ui.Signal[bool]
	newDBName    *ui.Signal[string]
	newKDF       *ui.Signal[string]
	newCipher    *ui.Signal[string]
	headerBadge  *ui.Signal[string]
	authErrSig   *ui.Signal[string]

	// Unlocked vault browser signals
	selGroupPath   *ui.Signal[string] // "__all__" or slash group path ("" for Root)
	showNewGroup   *ui.Signal[bool]
	newGroupDraft  *ui.Signal[string]
	selEntryID     *ui.Signal[string]
	entryFilterSig *ui.Signal[string]

	// Entry editor signals
	edTitle        *ui.Signal[string]
	edGroup        *ui.Signal[string]
	edUser         *ui.Signal[string]
	edPass         *ui.Signal[string]
	edShowPass     *ui.Signal[bool]
	passGenLen     *ui.Signal[int]
	passGenSymbols *ui.Signal[bool]
	edURL          *ui.Signal[string]
	edOTP          *ui.Signal[string]
	edShowOTP      *ui.Signal[bool]
	edNotes        *ui.Signal[string]
	edUpdatedAt    *ui.Signal[string]
	liveOTP        *ui.Signal[string]
	liveOTPRem     *ui.Signal[int]

	baseline     entryBaseline
	loadingEntry bool

	uiMu        sync.Mutex
	uiCtx       *ui.Context
	closed      bool
	stopTick    chan struct{}
	stopOnce    sync.Once
	edOTPMirror atomic.Value // string snapshot of edOTP for background ticker
}

func newKeePassSession(prov *Provider, ctx core.SessionContext) *keepassSession {
	initPath := ""
	initKeyFile := ""
	if prov.cfgStore != nil {
		cfg := prov.cfgStore.Get()
		initPath = cfg.KeePassLastDBPath
		initKeyFile = cfg.KeePassLastKeyFile
	}
	if len(ctx.Payload.Files) == 1 && strings.HasSuffix(strings.ToLower(ctx.Payload.Files[0]), ".kdbx") {
		initPath = ctx.Payload.Files[0]
	}

	prov.mu.RLock()
	isOpen := prov.vault != nil && prov.vault.db != nil
	isDirty := isOpen && prov.vault.dirty
	if isOpen && prov.vault.path != "" {
		initPath = prov.vault.path
	}
	prov.mu.RUnlock()

	if ctx.SubPlaceholder != nil {
		ctx.SubPlaceholder.Set(i18n.T("检索 KeePass 条目标题、用户名或网址…", "Search KeePass entries by title, username, or URL…"))
	}

	ks := &keepassSession{
		prov:           prov,
		ctx:            ctx,
		unlockedSig:    ui.NewSignal(isOpen),
		vaultRev:       ui.NewSignal[uint64](1),
		dirtySig:       ui.NewSignal(isDirty),
		editorDirtySig: ui.NewSignal(false),
		authBusy:       ui.NewSignal(false),
		saveBusy:       ui.NewSignal(false),
		confirmCtrl:    uikit.NewConfirmController(),
		panelMode:      ui.NewSignal(0),
		dbPathSig:      ui.NewSignal(initPath),
		keyFileSig:     ui.NewSignal(initKeyFile),
		masterPass:     ui.NewSignal(""),
		showAuthPass:   ui.NewSignal(false),
		newDBName:      ui.NewSignal("MyVault"),
		newKDF:         ui.NewSignal(string(kp.KDFArgon2id)),
		newCipher:      ui.NewSignal(string(kp.CipherAES256)),
		headerBadge:    ui.NewSignal(""),
		authErrSig:     ui.NewSignal(""),
		selGroupPath:   ui.NewSignal("__all__"),
		showNewGroup:   ui.NewSignal(false),
		newGroupDraft:  ui.NewSignal(""),
		selEntryID:     ui.NewSignal(""),
		entryFilterSig: ui.NewSignal(""),
		edTitle:        ui.NewSignal(""),
		edGroup:        ui.NewSignal(""),
		edUser:         ui.NewSignal(""),
		edPass:         ui.NewSignal(""),
		edShowPass:     ui.NewSignal(false),
		passGenLen:     ui.NewSignal(24),
		passGenSymbols: ui.NewSignal(true),
		edURL:          ui.NewSignal(""),
		edOTP:          ui.NewSignal(""),
		edShowOTP:      ui.NewSignal(false),
		edNotes:        ui.NewSignal(""),
		edUpdatedAt:    ui.NewSignal(""),
		liveOTP:        ui.NewSignal(""),
		liveOTPRem:     ui.NewSignal(0),
		stopTick:       make(chan struct{}),
	}

	ks.inspectSelectedHeader(initPath)
	if isOpen {
		ks.selectFirstAvailableEntry()
	}
	go ks.otpTickerLoop()
	return ks
}

func (ks *keepassSession) ManifestID() string            { return "keepass" }
func (ks *keepassSession) FeatureCode() string           { return "keepass.vault" }
func (ks *keepassSession) Title() string                 { return i18n.T("KeePass 密码库", "KeePass Vault") }
func (ks *keepassSession) Icon() *ui.SVG                 { return uikit.IconShield }
func (ks *keepassSession) PreferredWidth() int           { return 1140 }
func (ks *keepassSession) PreferredHeight() int          { return 680 }
func (ks *keepassSession) HideDetachedSearchInput() bool { return true }

// HasUnsavedChanges implements core.DirtySession so window close / session exit guards unsaved edits (UI5).
func (ks *keepassSession) HasUnsavedChanges() bool {
	if !ks.unlockedSig.Peek() {
		return false
	}
	return ks.dirtySig.Peek() || ks.editorDirtySig.Peek()
}

// ObserveUnsavedChanges reactively subscribes UI headers to unsaved entry or database state (UI5).
func (ks *keepassSession) ObserveUnsavedChanges() bool {
	if !ks.unlockedSig.Get() {
		return false
	}
	return ks.dirtySig.Get() || ks.editorDirtySig.Get()
}

// UnsavedChangesSummary describes pending KeePass entry or database modifications for confirmation dialogs (UI2 & UI5).
func (ks *keepassSession) UnsavedChangesSummary() string {
	switch {
	case ks.editorDirtySig.Peek() && ks.dirtySig.Peek():
		return i18n.T("当前条目表单与密码库均有尚未写入磁盘的修改。", "Both the active entry form and the vault database have unsaved modifications.")
	case ks.editorDirtySig.Peek():
		return fmt.Sprintf(i18n.T("当前条目“%s”有尚未保存的表单修改。", "Entry \"%s\" has unsaved form edits."), strings.TrimSpace(ks.edTitle.Peek()))
	case ks.dirtySig.Peek():
		return i18n.T("密码库在内存中有尚未加密保存到 .kdbx 文件的更改。", "The vault has in-memory changes not yet written to the .kdbx file.")
	default:
		return ""
	}
}

// SaveChanges commits any active entry form edits and persists the vault to disk.
func (ks *keepassSession) SaveChanges() {
	if !ks.unlockedSig.Peek() {
		return
	}
	if ks.editorDirtySig.Peek() && ks.selEntryID.Peek() != "" {
		ks.commitActiveEntryEdits()
		return
	}
	if ks.dirtySig.Peek() {
		ks.saveDatabaseToDisk()
	}
}

func (ks *keepassSession) recomputeEditorDirty() {
	if ks.loadingEntry || ks.selEntryID.Peek() == "" || ks.baseline.id == "" {
		ks.editorDirtySig.Set(false)
		return
	}
	dirty := ks.edTitle.Peek() != ks.baseline.title ||
		strings.Trim(ks.edGroup.Peek(), "/") != ks.baseline.group ||
		ks.edUser.Peek() != ks.baseline.user ||
		ks.edPass.Peek() != ks.baseline.pass ||
		ks.edURL.Peek() != ks.baseline.url ||
		strings.TrimSpace(ks.edOTP.Peek()) != ks.baseline.otp ||
		ks.edNotes.Peek() != ks.baseline.notes
	if ks.editorDirtySig.Peek() != dirty {
		ks.editorDirtySig.Set(dirty)
	}
}

func (ks *keepassSession) revertActiveEntryEdits() {
	if ks.selEntryID.Peek() == "" || ks.baseline.id == "" {
		return
	}
	ks.loadEntryIntoEditor(ks.baseline.id)
	ks.toast(i18n.T("已还原当前条目的未保存修改", "Reverted unsaved entry edits"))
}

func (ks *keepassSession) Close() {
	ks.stopOnce.Do(func() {
		ks.uiMu.Lock()
		ks.closed = true
		ks.uiCtx = nil
		ks.uiMu.Unlock()
		close(ks.stopTick)
	})
}

func (ks *keepassSession) postUI(fn func()) {
	ks.uiMu.Lock()
	c := ks.uiCtx
	closed := ks.closed
	ks.uiMu.Unlock()
	if closed || c == nil || fn == nil {
		return
	}
	c.Post(func() {
		ks.uiMu.Lock()
		stillOpen := !ks.closed
		ks.uiMu.Unlock()
		if stillOpen {
			fn()
		}
	})
}

func (ks *keepassSession) otpTickerLoop() {
	tk := time.NewTicker(1 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-ks.stopTick:
			return
		case <-tk.C:
			rawSeed, _ := ks.edOTPMirror.Load().(string)
			seed := strings.TrimSpace(rawSeed)
			if seed == "" {
				continue
			}
			code, rem, err := totp.GenerateNow(seed)
			if err != nil {
				continue
			}
			ks.prov.mu.RLock()
			stillOpen := ks.prov.vault != nil
			ks.prov.mu.RUnlock()
			if !stillOpen {
				continue
			}
			ks.postUI(func() {
				ks.liveOTP.Set(code)
				ks.liveOTPRem.Set(rem)
			})
		}
	}
}

func (ks *keepassSession) refreshLiveOTPNow() {
	seed := strings.TrimSpace(ks.edOTP.Peek())
	ks.edOTPMirror.Store(seed)
	if seed == "" {
		ks.liveOTP.Set("")
		ks.liveOTPRem.Set(0)
		return
	}
	code, rem, err := totp.GenerateNow(seed)
	if err != nil {
		ks.liveOTP.Set(i18n.T("无效密钥", "Invalid secret"))
		ks.liveOTPRem.Set(0)
		return
	}
	ks.liveOTP.Set(code)
	ks.liveOTPRem.Set(rem)
}

func formatOTPDisplay(code string) string {
	if len(code) == 6 && isDigits(code) {
		return code[:3] + " " + code[3:]
	}
	if len(code) == 8 && isDigits(code) {
		return code[:4] + " " + code[4:]
	}
	return code
}

func isDigits(v string) bool {
	for i := 0; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	return len(v) > 0
}

func (ks *keepassSession) inspectSelectedHeader(p string) {
	clean := core.ExpandUserPath(strings.TrimSpace(p))
	if clean == "" {
		ks.headerBadge.Set("")
		return
	}
	info, err := kp.InspectHeaderFile(clean)
	if err != nil {
		ks.headerBadge.Set("")
		return
	}
	ks.headerBadge.Set(fmt.Sprintf("KDBX %s  ·  %s  ·  %s", info.FormatVersion(), info.Cipher, info.KDFSummary()))
}

func (ks *keepassSession) buildCredentials(isCreate bool) (kp.Credentials, []byte, error) {
	pw := ks.masterPass.Peek()
	kfPath := core.ExpandUserPath(strings.TrimSpace(ks.keyFileSig.Peek()))
	var kfData []byte
	if kfPath != "" {
		var err error
		kfData, err = os.ReadFile(kfPath)
		if err != nil {
			return kp.Credentials{}, nil, fmt.Errorf("read keyfile: %w", err)
		}
	}
	switch {
	case pw != "" && len(kfData) > 0:
		return kp.NewCompositeCredentials(pw, kfData), kfData, nil
	case len(kfData) > 0:
		return kp.NewKeyFileCredentials(kfData), kfData, nil
	case pw != "":
		return kp.NewPasswordCredentials(pw), nil, nil
	case !isCreate:
		// Standard KeePass / KeePassXC vaults allow an empty master password ("").
		return kp.NewPasswordCredentials(""), nil, nil
	default:
		return kp.Credentials{}, nil, errors.New(i18n.T("新建密码库请输入主密码或选择密钥文件", "Enter master password or select a key file"))
	}
}

func (ks *keepassSession) unlockOrCreateVault() {
	if ks.authBusy.Peek() {
		return
	}
	dbPath := core.ExpandUserPath(strings.TrimSpace(ks.dbPathSig.Peek()))
	if dbPath == "" {
		ks.authErrSig.Set(i18n.T("请选择或输入 .kdbx 文件路径", "Please select or enter a .kdbx file path"))
		return
	}
	if !strings.HasSuffix(strings.ToLower(dbPath), ".kdbx") {
		dbPath += ".kdbx"
		ks.dbPathSig.Set(dbPath)
	}
	isCreate := ks.panelMode.Peek() == 1
	creds, kfData, err := ks.buildCredentials(isCreate)
	if err != nil {
		ks.authErrSig.Set(err.Error())
		return
	}
	pwWasEmpty := ks.masterPass.Peek() == ""

	ks.authErrSig.Set("")
	ks.authBusy.Set(true)

	if isCreate {
		name := strings.TrimSpace(ks.newDBName.Peek())
		if name == "" {
			name = "MyVault"
		}
		kdfChoice := kp.KDFType(ks.newKDF.Peek())
		cipherChoice := kp.CipherType(ks.newCipher.Peek())

		go func() {
			db := kp.NewDatabase(name)
			db.Generator = "myL4uncher"
			db.EnsureGroupPath("General")
			db.EnsureGroupPath("Servers")

			opts := kp.DefaultSaveOptions()
			opts.KDF = kdfChoice
			opts.Cipher = cipherChoice

			if mkErr := os.MkdirAll(filepath.Dir(dbPath), 0o755); mkErr != nil {
				ks.postUI(func() {
					ks.authBusy.Set(false)
					ks.authErrSig.Set(mkErr.Error())
				})
				return
			}
			if sErr := kp.SaveFile(dbPath, db, creds, opts); sErr != nil {
				ks.postUI(func() {
					ks.authBusy.Set(false)
					ks.authErrSig.Set(sErr.Error())
				})
				return
			}
			ks.postUI(func() {
				ks.authBusy.Set(false)
				ks.mountDatabase(dbPath, db, creds, opts)
				ks.toast(i18n.T("已创建并解锁密码库: ", "Created & unlocked vault: ") + filepath.Base(dbPath))
			})
		}()
		return
	}

	go func() {
		rawBytes, readErr := os.ReadFile(dbPath)
		if readErr != nil {
			ks.postUI(func() {
				ks.authBusy.Set(false)
				ks.authErrSig.Set(readErr.Error())
			})
			return
		}

		usedCreds := creds
		db, openErr := kp.Open(bytes.NewReader(rawBytes), usedCreds)
		// KeePass 2.x allows checking both "Master password" (left empty) and "Key file".
		// When password input is empty and a keyfile was provided, retry composite ("", kfData).
		if openErr != nil && pwWasEmpty && len(kfData) > 0 {
			compCreds := kp.NewCompositeCredentials("", kfData)
			if db2, err2 := kp.Open(bytes.NewReader(rawBytes), compCreds); err2 == nil {
				db = db2
				usedCreds = compCreds
				openErr = nil
			}
		}
		if openErr != nil {
			ks.postUI(func() {
				ks.authBusy.Set(false)
				ks.authErrSig.Set(i18n.T("解锁失败：主密码/密钥文件错误或文件损坏 (", "Unlock failed: ") + openErr.Error() + ")")
			})
			return
		}
		opts := kp.SaveOptionsFromHeader(db.Header)
		ks.postUI(func() {
			ks.authBusy.Set(false)
			ks.mountDatabase(dbPath, db, usedCreds, opts)
			ks.toast(i18n.T("已解锁密码库: ", "Unlocked KeePass vault: ") + filepath.Base(dbPath))
		})
	}()
}

func (ks *keepassSession) mountDatabase(dbPath string, db *kp.Database, creds kp.Credentials, opts kp.SaveOptions) {
	ks.prov.mu.Lock()
	ks.prov.vault = &unlockedVault{
		path:     dbPath,
		creds:    creds,
		saveOpts: opts,
		db:       db,
		dirty:    false,
	}
	ks.prov.mu.Unlock()

	if ks.prov.cfgStore != nil {
		kf := strings.TrimSpace(ks.keyFileSig.Peek())
		_ = ks.prov.cfgStore.Update(func(c *store.Config) {
			c.KeePassLastDBPath = dbPath
			c.KeePassLastKeyFile = kf
		})
	}

	ks.masterPass.Set("")
	ks.authErrSig.Set("")
	ks.dirtySig.Set(false)
	ks.editorDirtySig.Set(false)
	ks.unlockedSig.Set(true)
	ks.vaultRev.Set(ks.vaultRev.Peek() + 1)
	ks.selectFirstAvailableEntry()
}

func ensureNonZeroVaultUUIDs(g *kp.Group) {
	if g == nil {
		return
	}
	if g.UUID.IsZero() {
		g.UUID = kp.NewUUID()
	}
	for _, e := range g.Entries {
		if e.UUID.IsZero() {
			e.UUID = kp.NewUUID()
		}
		for i := range e.History {
			if e.History[i].UUID.IsZero() {
				e.History[i].UUID = kp.NewUUID()
			}
		}
	}
	for _, sub := range g.Groups {
		ensureNonZeroVaultUUIDs(sub)
	}
}

func (ks *keepassSession) saveDatabaseToDisk() {
	if ks.saveBusy.Peek() {
		return
	}
	if ks.editorDirtySig.Peek() && ks.selEntryID.Peek() != "" {
		ks.applyActiveEntryToMemory()
	}
	ks.prov.mu.Lock()
	v := ks.prov.vault
	if v == nil || v.db == nil {
		ks.prov.mu.Unlock()
		return
	}
	ensureNonZeroVaultUUIDs(v.db.Root)
	targetPath := v.path
	targetCreds := v.creds
	targetOpts := v.saveOpts
	ks.prov.mu.Unlock()

	ks.saveBusy.Set(true)
	go func() {
		var buf bytes.Buffer
		ks.prov.mu.RLock()
		var err error
		if ks.prov.vault != nil && ks.prov.vault.db != nil {
			err = kp.Save(&buf, ks.prov.vault.db, targetCreds, targetOpts)
		} else {
			err = errors.New("vault locked before save completed")
		}
		ks.prov.mu.RUnlock()

		if err == nil {
			err = store.WriteFileAtomic(targetPath, buf.Bytes())
		}

		if err == nil {
			ks.prov.mu.Lock()
			if ks.prov.vault != nil {
				ks.prov.vault.dirty = false
			}
			ks.prov.mu.Unlock()
		}

		ks.postUI(func() {
			ks.saveBusy.Set(false)
			if err != nil {
				ks.ctx.NotifyError(i18n.T("保存失败: ", "Save failed: ") + err.Error())
				return
			}
			ks.dirtySig.Set(false)
			ks.toast(i18n.T("已加密保存至 ", "Encrypted & saved to ") + filepath.Base(targetPath))
		})
	}()
}

func (ks *keepassSession) requestLockVault() {
	if !ks.HasUnsavedChanges() {
		ks.lockVault()
		return
	}
	ks.confirmCtrl.Ask(uikit.ConfirmRequest{
		Title:        i18n.T("锁定密码库前有未保存修改", "Unsaved Changes Before Locking"),
		Message:      i18n.T("锁定密码库会立即擦除内存中的密钥与未写入磁盘的更改。是否放弃更改并锁定？", "Locking the vault immediately wipes in-memory keys and unsaved edits. Discard changes and lock?"),
		Impact:       ks.UnsavedChangesSummary(),
		Severity:     dialog.SeverityWarning,
		ConfirmLabel: i18n.T("放弃更改并锁定", "Discard & Lock"),
		OnConfirm:    ks.lockVault,
	})
}

func (ks *keepassSession) lockVault() {
	ks.prov.mu.Lock()
	if ks.prov.vault != nil {
		ks.prov.vault.creds.Password = ""
		clear(ks.prov.vault.creds.KeyFileData)
		ks.prov.vault = nil
	}
	ks.prov.mu.Unlock()

	ks.loadingEntry = true
	ks.unlockedSig.Set(false)
	ks.dirtySig.Set(false)
	ks.editorDirtySig.Set(false)
	ks.baseline = entryBaseline{}
	ks.selEntryID.Set("")
	ks.edTitle.Set("")
	ks.edGroup.Set("")
	ks.edUser.Set("")
	ks.edPass.Set("")
	ks.edURL.Set("")
	ks.edOTP.Set("")
	ks.edOTPMirror.Store("")
	ks.edNotes.Set("")
	ks.edUpdatedAt.Set("")
	ks.liveOTP.Set("")
	ks.loadingEntry = false
	ks.toast(i18n.T("已锁定 KeePass 密码库并清除内存密钥", "KeePass vault locked & memory wiped"))
}

func (ks *keepassSession) selectFirstAvailableEntry() {
	ks.prov.mu.RLock()
	var firstID string
	if ks.prov.vault != nil && ks.prov.vault.db != nil {
		ks.prov.vault.db.WalkEntries(func(_ string, e *kp.Entry) bool {
			firstID = e.UUID.String()
			return false
		})
	}
	ks.prov.mu.RUnlock()
	if firstID != "" {
		ks.loadEntryIntoEditor(firstID)
	} else {
		ks.loadingEntry = true
		ks.baseline = entryBaseline{}
		ks.selEntryID.Set("")
		ks.editorDirtySig.Set(false)
		ks.loadingEntry = false
	}
}

func findEntryGroupPath(db *kp.Database, id kp.UUID) (*kp.Entry, string) {
	if db == nil {
		return nil, ""
	}
	var matched *kp.Entry
	var matchedGroup string
	db.WalkEntries(func(groupPath string, e *kp.Entry) bool {
		if e.UUID == id {
			matched = e
			matchedGroup = groupPath
			return false
		}
		return true
	})
	return matched, matchedGroup
}

func (ks *keepassSession) selectEntryWithGuard(uuidStr string) {
	if uuidStr == "" || uuidStr == ks.selEntryID.Peek() {
		return
	}
	if !ks.editorDirtySig.Peek() {
		ks.loadEntryIntoEditor(uuidStr)
		return
	}
	ks.confirmCtrl.Ask(uikit.ConfirmRequest{
		Title:        i18n.T("放弃当前条目的未保存修改？", "Discard Unsaved Entry Edits?"),
		Message:      i18n.T("切换到其他条目将丢失当前表单中尚未点击保存的修改。", "Switching entries will discard uncommitted edits in the inspector."),
		Impact:       ks.UnsavedChangesSummary(),
		Severity:     dialog.SeverityWarning,
		ConfirmLabel: i18n.T("放弃修改并切换", "Discard & Switch"),
		OnConfirm: func() {
			ks.loadEntryIntoEditor(uuidStr)
		},
	})
}

func (ks *keepassSession) loadEntryIntoEditor(uuidStr string) {
	id, err := kp.ParseUUID(uuidStr)
	if err != nil {
		return
	}
	ks.prov.mu.RLock()
	var found *kp.Entry
	var groupPath string
	if ks.prov.vault != nil && ks.prov.vault.db != nil {
		found, groupPath = findEntryGroupPath(ks.prov.vault.db, id)
	}
	if found == nil {
		ks.prov.mu.RUnlock()
		return
	}
	title := found.Title()
	user := found.Username()
	pass := found.Password()
	uStr := found.URL()
	otp := strings.TrimSpace(found.TOTPSecret())
	notes := found.Notes()
	updStr := ""
	if !found.UpdatedAt.IsZero() {
		updStr = found.UpdatedAt.Local().Format("2006-01-02 15:04:05")
	}
	ks.prov.mu.RUnlock()

	ks.loadingEntry = true
	ks.selEntryID.Set(uuidStr)
	ks.edTitle.Set(title)
	ks.edGroup.Set(groupPath)
	ks.edUser.Set(user)
	ks.edPass.Set(pass)
	ks.edShowPass.Set(false)
	ks.edURL.Set(uStr)
	ks.edOTP.Set(otp)
	ks.edOTPMirror.Store(otp)
	ks.edShowOTP.Set(false)
	ks.edNotes.Set(notes)
	ks.edUpdatedAt.Set(updStr)
	ks.baseline = entryBaseline{
		id:    uuidStr,
		title: title,
		group: strings.Trim(groupPath, "/"),
		user:  user,
		pass:  pass,
		url:   uStr,
		otp:   otp,
		notes: notes,
	}
	ks.editorDirtySig.Set(false)
	ks.loadingEntry = false
	ks.refreshLiveOTPNow()
}

func (ks *keepassSession) createNewEntry() {
	grpPath := ks.selGroupPath.Peek()
	if grpPath == "__all__" {
		grpPath = ""
	}
	ks.createNewEntryInGroup(grpPath)
}

func (ks *keepassSession) createNewEntryInGroup(grpPath string) {
	if ks.saveBusy.Peek() {
		return
	}
	if ks.editorDirtySig.Peek() && ks.selEntryID.Peek() != "" {
		ks.applyActiveEntryToMemory()
	}
	var newID string
	genLen := ks.passGenLen.Peek()
	if genLen <= 0 {
		genLen = 24
	}
	useSym := ks.passGenSymbols.Peek()

	ks.prov.mu.Lock()
	if ks.prov.vault != nil && ks.prov.vault.db != nil {
		grp := ks.prov.vault.db.EnsureGroupPath(grpPath)
		ent := kp.NewEntry(i18n.T("新账号条目", "New Account"))
		ent.SetField("UserName", "", false)
		ent.SetField("Password", generateStrongPassOpts(genLen, useSym), true)
		ent.SetField("URL", "", false)
		ent.SetField("Notes", "", false)
		grp.Entries = append(grp.Entries, ent)
		ks.prov.vault.dirty = true
		newID = ent.UUID.String()
	}
	ks.prov.mu.Unlock()

	if newID != "" {
		ks.dirtySig.Set(true)
		ks.vaultRev.Set(ks.vaultRev.Peek() + 1)
		ks.loadEntryIntoEditor(newID)
	}
}

func (ks *keepassSession) createNewGroupConfirm() {
	if ks.saveBusy.Peek() {
		return
	}
	name := strings.TrimSpace(ks.newGroupDraft.Peek())
	if name == "" {
		return
	}
	parent := ks.selGroupPath.Peek()
	if parent == "__all__" {
		parent = ""
	}
	fullPath := name
	if parent != "" && !strings.Contains(name, "/") {
		fullPath = parent + "/" + name
	}

	ks.prov.mu.Lock()
	if ks.prov.vault != nil && ks.prov.vault.db != nil {
		ks.prov.vault.db.EnsureGroupPath(fullPath)
		ks.prov.vault.dirty = true
	}
	ks.prov.mu.Unlock()

	ks.showNewGroup.Set(false)
	ks.newGroupDraft.Set("")
	ks.selGroupPath.Set(strings.Trim(fullPath, "/"))
	ks.dirtySig.Set(true)
	ks.vaultRev.Set(ks.vaultRev.Peek() + 1)
}

func (ks *keepassSession) requestDeleteEmptyGroup(groupPath string) {
	clean := strings.Trim(groupPath, "/")
	if clean == "" || clean == "__all__" {
		return
	}
	ks.confirmCtrl.Ask(uikit.ConfirmRequest{
		Title:        i18n.T("删除空分组", "Delete Empty Group"),
		Message:      fmt.Sprintf(i18n.T("确定要从密码库删除空分组“%s”吗？", "Delete empty group \"%s\" from the vault?"), clean),
		Impact:       fmt.Sprintf(i18n.T("将移除空分组 %s 并立即加密更新密码库文件。", "Removes empty group %s and saves the encrypted vault."), clean),
		Severity:     dialog.SeverityDanger,
		ConfirmLabel: i18n.T("删除空分组", "Delete Group"),
		OnConfirm: func() {
			ks.deleteEmptyGroup(clean)
		},
	})
}

func (ks *keepassSession) deleteEmptyGroup(groupPath string) {
	if ks.saveBusy.Peek() {
		return
	}
	clean := strings.Trim(groupPath, "/")
	if clean == "" || clean == "__all__" {
		return
	}
	var errMsg string
	removed := false
	ks.prov.mu.Lock()
	if ks.prov.vault != nil && ks.prov.vault.db != nil && ks.prov.vault.db.Root != nil {
		removed, errMsg = removeEmptySubgroup(ks.prov.vault.db.Root, "", clean)
		if removed {
			ks.prov.vault.dirty = true
		}
	}
	ks.prov.mu.Unlock()

	if errMsg != "" {
		ks.ctx.NotifyError(errMsg)
		return
	}
	if removed {
		if ks.selGroupPath.Peek() == clean {
			ks.selGroupPath.Set("__all__")
		}
		ks.dirtySig.Set(true)
		ks.vaultRev.Set(ks.vaultRev.Peek() + 1)
		ks.saveDatabaseToDisk()
	}
}

func removeEmptySubgroup(parent *kp.Group, prefix, target string) (bool, string) {
	if parent == nil {
		return false, ""
	}
	for i, sub := range parent.Groups {
		cur := sub.Name
		if prefix != "" {
			cur = prefix + "/" + sub.Name
		}
		if cur == target {
			if len(sub.Entries) > 0 || len(sub.Groups) > 0 {
				return false, i18n.T("仅可删除不含条目与子分组的空分组", "Only empty groups without entries or subgroups can be deleted")
			}
			parent.Groups = append(parent.Groups[:i], parent.Groups[i+1:]...)
			return true, ""
		}
		if strings.HasPrefix(target, cur+"/") {
			return removeEmptySubgroup(sub, cur, target)
		}
	}
	return false, ""
}

func (ks *keepassSession) applyActiveEntryToMemory() bool {
	id, err := kp.ParseUUID(ks.selEntryID.Peek())
	if err != nil {
		return false
	}
	title := strings.TrimSpace(ks.edTitle.Peek())
	if title == "" {
		title = "Untitled"
	}
	targetGroup := strings.Trim(ks.edGroup.Peek(), "/")
	user := ks.edUser.Peek()
	pass := ks.edPass.Peek()
	uStr := ks.edURL.Peek()
	otp := strings.TrimSpace(ks.edOTP.Peek())
	notes := ks.edNotes.Peek()
	nowUTC := time.Now().UTC().Truncate(time.Second)

	updated := false
	ks.prov.mu.Lock()
	if ks.prov.vault != nil && ks.prov.vault.db != nil {
		ent, curGroup := findEntryGroupPath(ks.prov.vault.db, id)
		if ent != nil {
			ent.SetField("Title", title, false)
			ent.SetField("UserName", user, false)
			ent.SetField("Password", pass, true)
			ent.SetField("URL", uStr, false)
			ent.SetField("Notes", notes, false)
			if otp != "" {
				ent.SetField("otp", otp, true)
			} else if ent.Fields != nil {
				delete(ent.Fields, "otp")
			}
			ent.UpdatedAt = nowUTC
			if curGroup != targetGroup && ks.prov.vault.db.Root != nil {
				if removeEntryFromGroup(ks.prov.vault.db.Root, id) {
					dst := ks.prov.vault.db.EnsureGroupPath(targetGroup)
					dst.Entries = append(dst.Entries, ent)
				}
			}
			ks.prov.vault.dirty = true
			updated = true
		}
	}
	ks.prov.mu.Unlock()
	if !updated {
		return false
	}

	ks.loadingEntry = true
	ks.edTitle.Set(title)
	ks.baseline = entryBaseline{
		id:    ks.selEntryID.Peek(),
		title: title,
		group: targetGroup,
		user:  user,
		pass:  pass,
		url:   uStr,
		otp:   otp,
		notes: notes,
	}
	ks.editorDirtySig.Set(false)
	ks.loadingEntry = false
	ks.edUpdatedAt.Set(nowUTC.Local().Format("2006-01-02 15:04:05"))
	ks.dirtySig.Set(true)
	ks.vaultRev.Set(ks.vaultRev.Peek() + 1)
	ks.refreshLiveOTPNow()
	return true
}

func (ks *keepassSession) commitActiveEntryEdits() {
	if ks.saveBusy.Peek() {
		return
	}
	if ks.applyActiveEntryToMemory() {
		ks.saveDatabaseToDisk()
	}
}

func cloneEntryForUndo(e *kp.Entry) *kp.Entry {
	if e == nil {
		return nil
	}
	cp := *e
	cp.Tags = slices.Clone(e.Tags)
	cp.Fields = maps.Clone(e.Fields)
	cp.FieldOrder = slices.Clone(e.FieldOrder)
	cp.CustomData = maps.Clone(e.CustomData)
	cp.History = slices.Clone(e.History)
	return &cp
}

func (ks *keepassSession) requestDeleteEntry(uuidStr string) {
	if ks.saveBusy.Peek() || uuidStr == "" {
		return
	}
	id, err := kp.ParseUUID(uuidStr)
	if err != nil {
		return
	}
	var entryTitle, entryGroup string
	ks.prov.mu.RLock()
	if ks.prov.vault != nil && ks.prov.vault.db != nil {
		if ent, gp := findEntryGroupPath(ks.prov.vault.db, id); ent != nil {
			entryTitle = ent.Title()
			entryGroup = gp
		}
	}
	ks.prov.mu.RUnlock()
	if entryTitle == "" {
		entryTitle = uuidStr
	}
	loc := entryGroup
	if loc == "" {
		loc = "/ Root"
	}
	ks.confirmCtrl.Ask(uikit.ConfirmRequest{
		Title:        i18n.T("删除密码库条目", "Delete Vault Entry"),
		Message:      fmt.Sprintf(i18n.T("确定要删除账号条目“%s”吗？", "Delete vault entry \"%s\"?"), entryTitle),
		Impact:       fmt.Sprintf(i18n.T("将从分组 %s 中移除该条目并保存密码库。删除后可通过通知栏一键撤销恢复。", "Removes this entry from %s and saves the vault. You can undo from the notification toast."), loc),
		Severity:     dialog.SeverityDanger,
		ConfirmLabel: i18n.T("确认删除", "Confirm Delete"),
		OnConfirm: func() {
			ks.deleteEntryByUUID(uuidStr)
		},
	})
}

func (ks *keepassSession) deleteEntryByUUID(uuidStr string) {
	if ks.saveBusy.Peek() {
		return
	}
	id, err := kp.ParseUUID(uuidStr)
	if err != nil {
		return
	}
	var savedClone *kp.Entry
	var savedGroup string
	removed := false
	ks.prov.mu.Lock()
	if ks.prov.vault != nil && ks.prov.vault.db != nil && ks.prov.vault.db.Root != nil {
		if ent, gp := findEntryGroupPath(ks.prov.vault.db, id); ent != nil {
			savedClone = cloneEntryForUndo(ent)
			savedGroup = gp
		}
		removed = removeEntryFromGroup(ks.prov.vault.db.Root, id)
		if removed {
			ks.prov.vault.dirty = true
		}
	}
	ks.prov.mu.Unlock()

	if removed {
		if ks.selEntryID.Peek() == uuidStr {
			ks.loadingEntry = true
			ks.baseline = entryBaseline{}
			ks.selEntryID.Set("")
			ks.editorDirtySig.Set(false)
			ks.loadingEntry = false
		}
		ks.dirtySig.Set(true)
		ks.vaultRev.Set(ks.vaultRev.Peek() + 1)
		if ks.selEntryID.Peek() == "" {
			ks.selectFirstAvailableEntry()
		}
		ks.saveDatabaseToDisk()
		if savedClone != nil {
			delTitle := savedClone.Title()
			ks.ctx.NotifyUndo(
				i18n.T("已删除条目: ", "Deleted entry: ")+delTitle,
				i18n.T("撤销", "Undo"),
				func() {
					ks.prov.mu.Lock()
					restoredID := ""
					if ks.prov.vault != nil && ks.prov.vault.db != nil {
						grp := ks.prov.vault.db.EnsureGroupPath(savedGroup)
						restored := cloneEntryForUndo(savedClone)
						grp.Entries = append(grp.Entries, restored)
						ks.prov.vault.dirty = true
						restoredID = restored.UUID.String()
					}
					ks.prov.mu.Unlock()
					if restoredID != "" {
						ks.dirtySig.Set(true)
						ks.vaultRev.Set(ks.vaultRev.Peek() + 1)
						ks.loadEntryIntoEditor(restoredID)
						ks.saveDatabaseToDisk()
					}
				},
			)
		}
	}
}

func removeEntryFromGroup(g *kp.Group, id kp.UUID) bool {
	if g == nil {
		return false
	}
	for i, e := range g.Entries {
		if e.UUID == id {
			g.Entries = append(g.Entries[:i], g.Entries[i+1:]...)
			return true
		}
	}
	for _, sub := range g.Groups {
		if removeEntryFromGroup(sub, id) {
			return true
		}
	}
	return false
}

func collectGroupPaths(g *kp.Group, prefix string, out *[]string) {
	if g == nil {
		return
	}
	for _, sub := range g.Groups {
		p := sub.Name
		if prefix != "" {
			p = prefix + "/" + sub.Name
		}
		*out = append(*out, p)
		collectGroupPaths(sub, p, out)
	}
}

func (ks *keepassSession) toast(msg string) {
	if ks.ctx.Toast != nil && msg != "" {
		ks.ctx.Toast(msg)
	}
}

func (ks *keepassSession) copySecret(label, val string) {
	if val == "" {
		return
	}
	if ks.ctx.CopyText != nil {
		ks.ctx.CopyText(val)
	}
	ks.toast(i18n.T("已复制 ", "Copied ") + label)
}

func (ks *keepassSession) Actions() []core.ActionItem {
	return []core.ActionItem{
		{ID: "new-entry", Title: i18n.T("新建账号密码条目", "New KeePass Entry"), Shortcut: "CmdOrCtrl+N", Run: ks.createNewEntry},
		{ID: "save-db", Title: i18n.T("加密保存密码库 (.kdbx)", "Save KeePass Database"), Shortcut: "CmdOrCtrl+S", Run: ks.saveDatabaseToDisk},
		{ID: "lock-db", Title: i18n.T("立即锁定密码库", "Lock KeePass Vault"), Shortcut: "CmdOrCtrl+L", Run: ks.requestLockVault},
	}
}

func (ks *keepassSession) Render() {
	ks.uiMu.Lock()
	ks.uiCtx = ui.Current()
	ks.uiMu.Unlock()
	ui.Shortcut(ui.Cmd, ui.KeyS, ks.saveDatabaseToDisk)
	ui.Shortcut(ui.Cmd, ui.KeyN, func() {
		if ks.unlockedSig.Peek() {
			ks.createNewEntry()
		}
	})
	ui.Shortcut(ui.Cmd, ui.KeyL, func() {
		if ks.unlockedSig.Peek() {
			ks.requestLockVault()
		}
	})
	ks.confirmCtrl.Mount()

	if ks.ctx.SubInput != nil {
		uikit.WatchChange(ks.ctx.SubInput, func(v string) {
			ks.entryFilterSig.Set(v)
		})
	}
	uikit.WatchChange(ks.dbPathSig, func(v string) {
		ks.inspectSelectedHeader(v)
	})
	for _, sig := range []*ui.Signal[string]{
		ks.edTitle, ks.edGroup, ks.edUser, ks.edPass, ks.edURL, ks.edOTP, ks.edNotes,
	} {
		uikit.WatchChange(sig, func(_ string) {
			ks.recomputeEditorDirty()
		})
	}
	uikit.WatchChange(ks.edOTP, func(_ string) {
		ks.refreshLiveOTPNow()
	})

	ui.Box().Style(uikit.PageFill).Children(func() {
		ui.DynamicOn(ks.unlockedSig.Get, func(unlocked bool) {
			if !unlocked {
				ks.renderAuthScreen()
			} else {
				ks.renderVaultWorkspace()
			}
		})
	})
}

func (ks *keepassSession) renderAuthScreen() {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Align(s.Center),
		s.Justify(s.Center),
		s.Padding(24),
	).Children(func() {
		ui.Column().Style(
			uikit.CardBox,
			s.Width(580),
			s.Padding(22, 24),
			s.Gap(12),
		).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Width(s.Fill)).Children(func() {
				ui.Icon(uikit.IconShield).Style(s.Width(18), s.Height(18), s.TextColor(s.Palette.Accent))
				ui.Text(i18n.TFunc("KeePass 密码库 (KDBX 3.1 / 4.x)", "KeePass Vault (KDBX 3.1 / 4.x)")).
					Style(s.FontSize(15), s.FontWeight(s.Bold), s.Grow(1))
				ui.DynamicOn(i18n.LangSignal.Get, func(lang string) {
					if lang == "en-US" {
						ui.Segmented(ks.panelMode, "Open Vault", "Create Vault").Label("KeePass Mode").Style(uikit.SquareControl)
					} else {
						ui.Segmented(ks.panelMode, "打开密码库", "新建密码库").Label("KeePass Mode").Style(uikit.SquareControl)
					}
				})
			})

			ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill)).Children(func() {
					ui.Text(i18n.TFunc("密码库路径 (.kdbx)", "Database File (.kdbx)")).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.Grow(1))
					ui.Text(func() string { return ks.headerBadge.Get() }).
						Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.Accent), s.SingleLine(true))
				})
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Width(s.Fill)).Children(func() {
					ui.TextInput(ks.dbPathSig).
						Placeholder("~/Passwords.kdbx").
						Label("KDBX Path").
						Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(12))
					uikit.SecondaryButtonSM(i18n.TFunc("选择…", "Browse…"), func() {
						win := desktop.CurrentWindow()
						isCreate := ks.panelMode.Peek() == 1
						go func() {
							if isCreate {
								p, err := desktop.Dialog.Save(desktop.SaveDialogOptions{Parent: win, DefaultPath: "vault.kdbx"})
								if err == nil && p != "" && win != nil {
									win.Update(func() { ks.dbPathSig.Set(p) })
								}
							} else {
								paths, err := desktop.Dialog.Open(desktop.OpenDialogOptions{
									Parent:  win,
									Title:   "Select KeePass .kdbx Database",
									Filters: []desktop.FileFilter{{Name: "KeePass KDBX", Extensions: []string{"kdbx"}}},
								})
								if err == nil && len(paths) > 0 && win != nil {
									win.Update(func() { ks.dbPathSig.Set(paths[0]) })
								}
							}
						}()
					})
				})
			})

			ui.Show(func() bool { return ks.panelMode.Get() == 1 }, func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.Text(i18n.TFunc("库名称", "Vault Name")).Style(s.Width(76), s.FontSize(12))
					ui.TextInput(ks.newDBName).Label("Vault Name").Style(uikit.SquareInput, s.Grow(1))
				})
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
					ui.Text("KDF / Cipher").Style(s.Width(76), s.FontSize(12))
					ui.SelectNamed(ks.newKDF, []string{string(kp.KDFArgon2id), string(kp.KDFArgon2d), string(kp.KDFAES)}, func(v string) string {
						switch kp.KDFType(v) {
						case kp.KDFArgon2d:
							return "Argon2d"
						case kp.KDFAES:
							return "AES-KDF"
						default:
							return "Argon2id (Recommended)"
						}
					}).Label("KDF").Style(uikit.SquareControl, s.Grow(1))

					ui.SelectNamed(ks.newCipher, []string{string(kp.CipherAES256), string(kp.CipherChaCha20), string(kp.CipherTwofish)}, func(v string) string {
						switch kp.CipherType(v) {
						case kp.CipherChaCha20:
							return "ChaCha20"
						case kp.CipherTwofish:
							return "Twofish-CBC"
						default:
							return "AES-256-CBC"
						}
					}).Label("Cipher").Style(uikit.SquareControl, s.Grow(1))
				})
			})

			ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TFunc("主密码 (Master Password)", "Master Password")).Style(s.FontSize(12), s.FontWeight(s.Semibold))
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Width(s.Fill)).Children(func() {
					ui.Dynamic(func() {
						show := ks.showAuthPass.Get()
						inp := ui.TextInput(ks.masterPass).
							Placeholder(i18n.TFunc("输入密码库主密码（无密码库可直接解锁）…", "Enter master password (leave empty for passwordless vault)…")).
							OnSubmit(ks.unlockOrCreateVault)
						if !show {
							inp.Password(true)
						}
						inp.AutoFocus().Label("Master Password").Style(uikit.SquareInput, s.Grow(1))
					})
					uikit.SecondaryButtonSM(func() string {
						if ks.showAuthPass.Get() {
							return i18n.T("隐藏", "Hide")
						}
						return i18n.T("显示", "Show")
					}, func() {
						ks.showAuthPass.Set(!ks.showAuthPass.Peek())
					})
				})
			})

			ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.Text(i18n.TFunc("密钥文件 Key File（可选）", "Key File (Optional)")).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Width(s.Fill)).Children(func() {
					ui.TextInput(ks.keyFileSig).
						Placeholder(i18n.TFunc("可选：XML / 二进制密钥文件路径…", "Optional key file path…")).
						Label("Key File Path").
						Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(12))
					ui.Show(func() bool { return strings.TrimSpace(ks.keyFileSig.Get()) != "" }, func() {
						uikit.SecondaryButtonSM(i18n.TFunc("清除", "Clear"), func() { ks.keyFileSig.Set("") })
					})
					uikit.SecondaryButtonSM(i18n.TFunc("选择…", "Browse…"), func() {
						win := desktop.CurrentWindow()
						go func() {
							paths, err := desktop.Dialog.Open(desktop.OpenDialogOptions{Parent: win, Title: "Select Key File"})
							if err == nil && len(paths) > 0 && win != nil {
								win.Update(func() { ks.keyFileSig.Set(paths[0]) })
							}
						}()
					})
				})
			})

			ui.Dynamic(func() {
				if errMsg := ks.authErrSig.Get(); errMsg != "" {
					uikit.InlineAlertDismissible(errMsg, true, func() {
						ks.authErrSig.Set("")
					})
				}
			})

			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Dynamic(func() {
					busy := ks.authBusy.Get()
					mode := ks.panelMode.Get()
					lbl := i18n.T("解锁密码库", "Unlock Vault")
					loadLbl := i18n.T("正在派生密钥并解锁…", "Deriving KDF & Unlocking…")
					if mode == 1 {
						lbl = i18n.T("创建并解锁密码库", "Create & Unlock Vault")
						loadLbl = i18n.T("正在加密创建密码库…", "Encrypting & Creating…")
					}
					uikit.Button(button.Options{
						Label:          lbl,
						Variant:        button.VariantPrimary,
						Size:           button.SizeMD,
						Loading:        busy,
						LoadingLabel:   loadLbl,
						LoadingTooltip: loadLbl,
						OnClick:        ks.unlockOrCreateVault,
					})
				})
			})
		})
	})
}

func (ks *keepassSession) renderVaultWorkspace() {
	ui.Column().Style(uikit.PageFill).Children(func() {
		ui.Row().Style(uikit.ToolbarRow, s.Background(s.Palette.Surface)).Children(func() {
			uikit.StatusBadge(i18n.T("已解锁", "UNLOCKED"), components.ToneSuccess)
			ui.Text(func() string {
				_ = ks.vaultRev.Get()
				ks.prov.mu.RLock()
				defer ks.prov.mu.RUnlock()
				if ks.prov.vault == nil || ks.prov.vault.db == nil {
					return ""
				}
				v := ks.prov.vault
				total := 0
				v.db.WalkEntries(func(_ string, _ *kp.Entry) bool {
					total++
					return true
				})
				return fmt.Sprintf("%s  (%s · %s · %d %s)",
					filepath.Base(v.path),
					v.saveOpts.Cipher,
					v.saveOpts.KDF,
					total,
					i18n.T("条记录", "entries"),
				)
			}).Style(s.FontSize(12.5), s.FontWeight(s.Bold), s.SingleLine(true))

			uikit.PrimaryButtonSM(i18n.TFunc("+ 新建条目", "+ New Entry"), ks.createNewEntry)
			uikit.SecondaryButtonSM(i18n.TFunc("+ 新建分组", "+ New Group"), func() {
				ks.showNewGroup.Set(!ks.showNewGroup.Peek())
			})

			ui.Spacer()

			ui.Dynamic(func() {
				saving := ks.saveBusy.Get()
				dirty := ks.dirtySig.Get() || ks.editorDirtySig.Get()
				if dirty {
					uikit.Button(button.Options{
						Label:          i18n.T("保存更改*", "Save Vault*"),
						Variant:        button.VariantPrimary,
						Size:           button.SizeSM,
						Loading:        saving,
						LoadingLabel:   i18n.T("正在保存…", "Saving…"),
						LoadingTooltip: i18n.T("正在执行密钥派生并原子写入 .kdbx 文件…", "Encrypting and writing .kdbx database…"),
						OnClick:        ks.saveDatabaseToDisk,
					})
				} else {
					uikit.Button(button.Options{
						Label:          i18n.T("已加密保存", "Saved"),
						Variant:        button.VariantSecondary,
						Size:           button.SizeSM,
						Loading:        saving,
						LoadingLabel:   i18n.T("正在保存…", "Saving…"),
						Disabled:       !saving,
						DisabledReason: i18n.T("所有更改均已加密保存至磁盘", "All vault changes are already saved to disk"),
						OnClick:        ks.saveDatabaseToDisk,
					})
				}
			})
			uikit.SecondaryButtonSM(i18n.TFunc("锁定密码库", "Lock Vault"), ks.requestLockVault)
		})
		ui.Divider()

		ui.Row().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Direction(s.Horizontal), s.Gap(0)).Children(func() {
			ks.renderGroupColumn()
			uikit.VDivider()
			ks.renderEntryListColumn()
			uikit.VDivider()
			ks.renderEntryInspectorColumn()
		})
	})
}

func (ks *keepassSession) renderGroupColumn() {
	ui.Column().Style(
		s.Width(220),
		s.Height(s.Fill),
		s.NoShrink(true),
		s.Background(s.Palette.Surface),
		s.Gap(0),
	).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Height(34), s.Padding(0, 10), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			ui.Text(i18n.TFunc("分组目录树", "GROUPS")).Style(uikit.SectionHeading, s.Grow(1))
		})
		ui.Divider()

		ui.Show(ks.showNewGroup.Get, func() {
			ui.Column().Style(s.Padding(6, 8), s.Gap(4), s.Width(s.Fill)).Children(func() {
				ui.TextInput(ks.newGroupDraft).
					Placeholder(i18n.TFunc("分组名 (支持 A/B)…", "Group name…")).
					OnSubmit(ks.createNewGroupConfirm).
					Label("New group name").
					Style(uikit.SquareInput, s.Width(s.Fill), s.FontSize(12))
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4)).Children(func() {
					uikit.PrimaryButtonSM(i18n.TFunc("创建", "Add"), ks.createNewGroupConfirm)
					uikit.SecondaryButtonSM(i18n.TFunc("取消", "Cancel"), func() {
						ks.showNewGroup.Set(false)
						ks.newGroupDraft.Set("")
					})
				})
			})
			ui.Divider()
		})

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Padding(6)).Children(func() {
			ui.Dynamic(func() {
				_ = ks.vaultRev.Get()
				selGrp := ks.selGroupPath.Get()

				var groups []string
				counts := map[string]int{}
				totalCount := 0
				ks.prov.mu.RLock()
				if ks.prov.vault != nil && ks.prov.vault.db != nil && ks.prov.vault.db.Root != nil {
					collectGroupPaths(ks.prov.vault.db.Root, "", &groups)
					ks.prov.vault.db.WalkEntries(func(gp string, _ *kp.Entry) bool {
						totalCount++
						counts[gp]++
						return true
					})
				}
				ks.prov.mu.RUnlock()

				ks.renderGroupRow("__all__", i18n.T("全部条目", "All Entries"), 0, totalCount, selGrp == "__all__")
				ks.renderGroupRow("", i18n.T("/ 根分组", "/ Root"), 0, counts[""], selGrp == "")
				for _, gp := range groups {
					depth := strings.Count(gp, "/") + 1
					base := gp
					if idx := strings.LastIndexByte(gp, '/'); idx >= 0 {
						base = gp[idx+1:]
					}
					ks.renderGroupRow(gp, base, depth, counts[gp], selGrp == gp)
				}
			})
		})
	})
}

func (ks *keepassSession) renderGroupRow(groupPath, label string, depth, count int, active bool) {
	indent := 8 + depth*12
	bg := s.Transparent
	fg := s.Palette.Text
	countFg := s.Palette.TextMuted
	if active {
		bg = s.Palette.SurfaceHover
		fg = s.Palette.Accent
		countFg = s.Palette.Accent
	}
	gpCopy := groupPath
	btn := ui.ButtonBase().
		Focusable().
		Label(label).
		Style(uikit.SquareControl, s.Width(s.Fill)).
		OnClick(func() { ks.selGroupPath.Set(gpCopy) }).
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
				ui.Icon(uikit.IconFolder).Style(s.Width(13), s.Height(13), s.TextColor(fg), s.NoShrink(true))
				ui.Text(label).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(fg), s.Grow(1), s.SingleLine(true))
				ui.Text(fmt.Sprintf("%d", count)).Style(s.Font("monospace"), s.FontSize(10.5), s.TextColor(countFg), s.NoShrink(true))
			})
		})

	btn.ContextMenu(func(m *ui.Menu) {
		uikit.StyleMenu(m)
		targetGrp := gpCopy
		if targetGrp == "__all__" {
			targetGrp = ""
		}
		m.Item(i18n.T("在此分组新建条目", "New Entry in Group")).OnClick(func() {
			ks.selGroupPath.Set(gpCopy)
			ks.createNewEntryInGroup(targetGrp)
		})
		m.Item(i18n.T("新建子分组…", "New Subgroup…")).OnClick(func() {
			ks.selGroupPath.Set(gpCopy)
			ks.showNewGroup.Set(true)
		})
		if gpCopy != "" && gpCopy != "__all__" {
			m.Separator()
			m.Item(i18n.T("删除空分组", "Delete Empty Group")).Danger().Disabled(count > 0).OnClick(func() {
				ks.requestDeleteEmptyGroup(gpCopy)
			})
		}
	})
}

func (ks *keepassSession) renderEntryListColumn() {
	ui.Column().Style(
		s.Width(288),
		s.Height(s.Fill),
		s.NoShrink(true),
		s.Gap(0),
	).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Padding(6, 8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			uikit.SearchInput(ks.entryFilterSig, i18n.TFunc("过滤条目标题、账号、网址…", "Filter title, user, URL…"), nil)
		})
		ui.Divider()

		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.Height(0), s.Padding(6)).Children(func() {
			ui.Dynamic(func() {
				_ = ks.vaultRev.Get()
				selGrp := ks.selGroupPath.Get()
				q := strings.ToLower(strings.TrimSpace(ks.entryFilterSig.Get()))
				activeID := ks.selEntryID.Get()

				type rowItem struct {
					id      string
					group   string
					title   string
					user    string
					pass    string
					urlStr  string
					otpSeed string
				}
				var rows []rowItem
				groupTotal := 0
				ks.prov.mu.RLock()
				if ks.prov.vault != nil && ks.prov.vault.db != nil {
					ks.prov.vault.db.WalkEntries(func(gp string, e *kp.Entry) bool {
						if selGrp != "__all__" && gp != selGrp {
							return true
						}
						groupTotal++
						t := e.Title()
						u := e.Username()
						urlVal := e.URL()
						if q != "" {
							hay := strings.ToLower(t + " " + u + " " + urlVal + " " + gp)
							if !strings.Contains(hay, q) {
								return true
							}
						}
						rows = append(rows, rowItem{
							id:      e.UUID.String(),
							group:   gp,
							title:   t,
							user:    u,
							pass:    e.Password(),
							urlStr:  urlVal,
							otpSeed: e.TOTPSecret(),
						})
						return true
					})
				}
				ks.prov.mu.RUnlock()

				if q != "" {
					ui.Row().Style(
						s.Direction(s.Horizontal),
						s.Align(s.Center),
						s.Gap(6),
						s.Padding(4, 8),
						s.Margin(0, 0, 4, 0),
						s.Width(s.Fill),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
					).Children(func() {
						ui.Text(fmt.Sprintf(i18n.T("显示 %d / %d 条", "Showing %d of %d"), len(rows), groupTotal)).
							Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
						uikit.SecondaryButtonSM(i18n.T("清除", "Clear"), func() {
							ks.entryFilterSig.Set("")
							if ks.ctx.SubInput != nil {
								ks.ctx.SubInput.Set("")
							}
						})
					})
				}

				if len(rows) == 0 {
					ui.Text(i18n.TFunc("当前分组或筛选条件下暂无条目", "No matching entries in this group")).
						Style(s.Padding(12), s.FontSize(12), s.TextColor(s.Palette.TextMuted))
					return
				}

				for _, r := range rows {
					rCopy := r
					isSel := rCopy.id == activeID
					bg := s.Transparent
					fg := s.Palette.Text
					subFg := s.Palette.TextMuted
					hoverBg := s.Palette.SurfaceHover
					if isSel {
						bg = s.Palette.Accent
						fg = s.Palette.AccentText
						subFg = s.Palette.AccentText
						hoverBg = s.Palette.Accent
					}
					btn := ui.ButtonBase().
						Focusable().
						Label(rCopy.title).
						Style(uikit.SquareControl, s.Width(s.Fill)).
						OnClick(func() { ks.selectEntryWithGuard(rCopy.id) }).
						Children(func() {
							ui.Column().Style(
								s.Width(s.Fill),
								s.Padding(6, 10),
								s.Gap(2),
								s.Radius(0),
								s.Background(bg),
								s.Hover(s.Background(hoverBg)),
							).Children(func() {
								ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
									ui.Icon(uikit.IconKey).Style(s.Width(12), s.Height(12), s.TextColor(fg), s.NoShrink(true))
									ui.Text(rCopy.title).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(fg), s.Grow(1), s.SingleLine(true))
									if rCopy.otpSeed != "" {
										ui.Text("2FA").Style(s.Font("monospace"), s.FontSize(10), s.FontWeight(s.Bold), s.TextColor(subFg))
									}
								})
								if rCopy.user != "" || rCopy.group != "" {
									meta := rCopy.user
									if rCopy.group != "" && meta != "" {
										meta = rCopy.group + " · " + meta
									} else if meta == "" {
										meta = rCopy.group
									}
									ui.Text(meta).Style(s.FontSize(11), s.TextColor(subFg), s.SingleLine(true))
								}
							})
						})

					btn.ContextMenu(func(m *ui.Menu) {
						uikit.StyleMenu(m)
						m.Item(i18n.T("复制密码", "Copy Password")).Disabled(rCopy.pass == "").OnClick(func() {
							ks.copySecret(i18n.T("密码", "password"), rCopy.pass)
						})
						m.Item(i18n.T("复制账号 / 用户名", "Copy Username")).Disabled(rCopy.user == "").OnClick(func() {
							ks.copySecret(i18n.T("用户名", "username"), rCopy.user)
						})
						if rCopy.otpSeed != "" {
							m.Item(i18n.T("复制 TOTP 动态验证码", "Copy Current TOTP Code")).OnClick(func() {
								if code, _, err := totp.GenerateNow(rCopy.otpSeed); err == nil {
									ks.copySecret("TOTP", code)
								}
							})
						}
						if strings.TrimSpace(rCopy.urlStr) != "" {
							m.Item(i18n.T("在浏览器打开网址", "Open URL in Browser")).OnClick(func() {
								_ = desktop.Shell.OpenExternal(strings.TrimSpace(rCopy.urlStr))
							})
						}
						m.Separator()
						m.Item(i18n.T("删除此条目", "Delete Entry")).Danger().OnClick(func() {
							ks.requestDeleteEntry(rCopy.id)
						})
					})
				}
			})
		})
	})
}

func (ks *keepassSession) renderEntryInspectorColumn() {
	ui.ScrollView().Style(s.Grow(1), s.Width(0), s.Height(s.Fill), s.Padding(14, 18)).Children(func() {
		ui.Dynamic(func() {
			selID := ks.selEntryID.Get()
			if selID == "" {
				ui.Column().Style(s.Width(s.Fill), s.Padding(24), s.Gap(8)).Children(func() {
					ui.Text(i18n.TFunc("在左侧选择一条账号记录或点击“+ 新建条目”", "Select an entry on the left or click '+ New Entry'")).
						Style(s.FontSize(13), s.TextColor(s.Palette.TextMuted))
				})
				return
			}

			ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
				// Unsaved entry edit banner (UI5)
				ui.Show(ks.editorDirtySig.Get, func() {
					ui.Row().Style(
						s.Direction(s.Horizontal),
						s.Align(s.Center),
						s.Gap(8),
						s.Padding(6, 10),
						s.Width(s.Fill),
						s.Background(s.Palette.Surface),
						s.BorderWidth(1, 1, 1, 3),
						s.BorderColor(s.Palette.Warning),
					).Children(func() {
						uikit.StatusBadge(i18n.T("未保存修改 *", "Unsaved Edits *"), components.ToneWarning)
						ui.Text(i18n.TFunc("当前条目有未提交的表单修改", "Active entry has uncommitted edits")).
							Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1), s.SingleLine(true))
						uikit.SecondaryButtonSM(i18n.TFunc("还原修改", "Revert"), ks.revertActiveEntryEdits)
					})
				})

				// Title & Assigned Group
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(10), s.Width(s.Fill)).Children(func() {
					ui.Column().Style(s.Grow(1), s.Gap(4)).Children(func() {
						ui.Text(i18n.TFunc("标题 (Title)", "Title")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						ui.TextInput(ks.edTitle).Label("Entry Title").Style(uikit.SquareInput, s.Width(s.Fill))
					})
					ui.Column().Style(s.Width(190), s.NoShrink(true), s.Gap(4)).Children(func() {
						ui.Text(i18n.TFunc("所属分组 (Group)", "Group")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						ui.Dynamic(func() {
							_ = ks.vaultRev.Get()
							var groups []string
							ks.prov.mu.RLock()
							if ks.prov.vault != nil && ks.prov.vault.db != nil && ks.prov.vault.db.Root != nil {
								collectGroupPaths(ks.prov.vault.db.Root, "", &groups)
							}
							ks.prov.mu.RUnlock()
							opts := make([]string, 0, len(groups)+1)
							opts = append(opts, "")
							opts = append(opts, groups...)
							ui.SelectNamed(ks.edGroup, opts, func(v string) string {
								if v == "" {
									return i18n.T("/ 根分组", "/ Root")
								}
								return v
							}).Label("Entry Group").Style(uikit.SquareControl, s.Width(s.Fill))
						})
					})
				})

				// Username
				ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
					ui.Text(i18n.TFunc("用户名 / 账号 (Username)", "Username")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Width(s.Fill)).Children(func() {
						ui.TextInput(ks.edUser).Label("Entry Username").Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"))
						ui.Dynamic(func() {
							empty := ks.edUser.Get() == ""
							uikit.Button(button.Options{
								Label:          i18n.T("复制账号", "Copy User"),
								Variant:        button.VariantSecondary,
								Size:           button.SizeSM,
								Disabled:       empty,
								DisabledReason: i18n.T("用户名当前为空", "Username field is empty"),
								OnClick: func() {
									ks.copySecret(i18n.T("用户名", "username"), ks.edUser.Peek())
								},
							})
						})
					})
				})

				// Password & Generator Policy Strip
				ui.Column().Style(s.Gap(5), s.Width(s.Fill)).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.Width(s.Fill)).Children(func() {
						ui.Text(i18n.TFunc("密码 (Password)", "Password")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Grow(1))
						ui.Dynamic(func() {
							curLen := ks.passGenLen.Get()
							for _, ln := range []int{16, 24, 32} {
								lnCopy := ln
								uikit.ChipButton(fmt.Sprintf("%d", lnCopy), i18n.T("生成密码长度", "Password length"), curLen == lnCopy, func() {
									ks.passGenLen.Set(lnCopy)
								})
							}
							useSym := ks.passGenSymbols.Get()
							uikit.ChipButton(i18n.T("!@# 符号", "Symbols"), i18n.T("生成密码包含特殊字符", "Include symbols"), useSym, func() {
								ks.passGenSymbols.Set(!ks.passGenSymbols.Peek())
							})
						})
					})
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Width(s.Fill)).Children(func() {
						ui.Dynamic(func() {
							show := ks.edShowPass.Get()
							inp := ui.TextInput(ks.edPass)
							if !show {
								inp.Password(true)
							}
							inp.Label("Entry Password").Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"))
						})
						uikit.SecondaryButtonSM(func() string {
							if ks.edShowPass.Get() {
								return i18n.T("隐藏", "Hide")
							}
							return i18n.T("显示", "Show")
						}, func() {
							ks.edShowPass.Set(!ks.edShowPass.Peek())
						})
						uikit.SecondaryButtonSM(i18n.TFunc("随机生成", "Generate"), func() {
							ks.edPass.Set(generateStrongPassOpts(ks.passGenLen.Peek(), ks.passGenSymbols.Peek()))
						})
						ui.Dynamic(func() {
							empty := ks.edPass.Get() == ""
							uikit.Button(button.Options{
								Label:          i18n.T("复制密码", "Copy Pass"),
								Variant:        button.VariantPrimary,
								Size:           button.SizeSM,
								Disabled:       empty,
								DisabledReason: i18n.T("密码字段当前为空", "Password field is empty"),
								OnClick: func() {
									ks.copySecret(i18n.T("密码", "password"), ks.edPass.Peek())
								},
							})
						})
					})
				})

				// URL
				ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
					ui.Text(i18n.TFunc("网址 (URL)", "URL")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Width(s.Fill)).Children(func() {
						ui.TextInput(ks.edURL).Placeholder("https://...").Label("Entry URL").Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"))
						ui.Dynamic(func() {
							uVal := strings.TrimSpace(ks.edURL.Get())
							empty := uVal == ""
							uikit.Button(button.Options{
								Label:          i18n.T("复制", "Copy"),
								Variant:        button.VariantSecondary,
								Size:           button.SizeSM,
								Disabled:       empty,
								DisabledReason: i18n.T("网址字段当前为空", "URL field is empty"),
								OnClick: func() {
									ks.copySecret("URL", strings.TrimSpace(ks.edURL.Peek()))
								},
							})
							uikit.Button(button.Options{
								Label:          i18n.T("打开", "Open"),
								Variant:        button.VariantSecondary,
								Size:           button.SizeSM,
								Disabled:       empty,
								DisabledReason: i18n.T("请先填写网址后再打开浏览器", "Enter a URL first to open in browser"),
								OnClick: func() {
									if u := strings.TrimSpace(ks.edURL.Peek()); u != "" {
										_ = desktop.Shell.OpenExternal(u)
									}
								},
							})
						})
					})
				})

				// TOTP Secret + Live 6-digit code & visual 30s countdown bar
				ui.Column().Style(s.Gap(5), s.Width(s.Fill)).Children(func() {
					ui.Text(i18n.TFunc("TOTP 动态口令密钥 (Base32 或 otpauth://)", "TOTP Secret (Base32 or otpauth://)")).
						Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Width(s.Fill)).Children(func() {
						ui.Dynamic(func() {
							showOTP := ks.edShowOTP.Get()
							inp := ui.TextInput(ks.edOTP).
								Placeholder("JBSWY3DPEHPK3PXP / otpauth://totp/...")
							if !showOTP {
								inp.Password(true)
							}
							inp.Label("TOTP Secret").Style(uikit.SquareInput, s.Grow(1), s.Font("monospace"), s.FontSize(12))
						})
						uikit.SecondaryButtonSM(func() string {
							if ks.edShowOTP.Get() {
								return i18n.T("隐藏密钥", "Hide")
							}
							return i18n.T("显示密钥", "Show")
						}, func() {
							ks.edShowOTP.Set(!ks.edShowOTP.Peek())
						})
					})

					ui.Dynamic(func() {
						code := ks.liveOTP.Get()
						rem := ks.liveOTPRem.Get()
						if code == "" {
							return
						}
						barCol := s.Palette.Accent
						if rem > 0 && rem <= 5 {
							barCol = s.Palette.Warning
						}
						pct := float32(rem) / 30.0
						if pct < 0 {
							pct = 0
						} else if pct > 1 {
							pct = 1
						}
						ui.Column().Style(uikit.CardBox, s.Padding(8, 12), s.Gap(6)).Children(func() {
							ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.Width(s.Fill)).Children(func() {
								ui.Text("TOTP 2FA").Style(s.Font("monospace"), s.FontSize(11), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
								ui.Text(formatOTPDisplay(code)).Style(s.Font("monospace"), s.FontSize(17), s.FontWeight(s.Bold), s.TextColor(barCol))
								if rem > 0 {
									ui.Text(fmt.Sprintf("%ds", rem)).Style(s.Font("monospace"), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
								}
								ui.Spacer()
								validOTP := isDigits(code)
								uikit.Button(button.Options{
									Label:          i18n.T("复制验证码", "Copy OTP"),
									Variant:        button.VariantPrimary,
									Size:           button.SizeSM,
									Disabled:       !validOTP,
									DisabledReason: i18n.T("TOTP 密钥格式无效，无法生成验证码", "TOTP secret is invalid"),
									OnClick: func() {
										if isDigits(code) {
											ks.copySecret("TOTP", code)
										}
									},
								})
							})
							if rem > 0 {
								ui.Row().Style(s.Width(s.Fill), s.Height(3), s.Background(s.Palette.Background), s.Gap(0)).Children(func() {
									ui.Box().Style(s.Grow(pct*100), s.Height(3), s.Background(barCol))
									if pct < 1 {
										ui.Box().Style(s.Grow((1-pct)*100), s.Height(3))
									}
								})
							}
						})
					})
				})

				// Notes
				ui.Column().Style(s.Gap(4), s.Width(s.Fill)).Children(func() {
					ui.Text(i18n.TFunc("备注 (Notes)", "Notes")).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					ui.TextArea(ks.edNotes).
						Placeholder(i18n.TFunc("备用恢复码、SSH 指纹或附加说明…", "Recovery codes, SSH fingerprints, or extra notes…")).
						Label("Entry Notes").
						Style(uikit.SquareInput, s.Width(s.Fill), s.Height(104), s.Font("monospace"), s.FontSize(12))
				})

				// Bottom Action Row with consequence-aware delete confirmation & UpdatedAt metadata
				ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.Width(s.Fill), s.Wrap(true)).Children(func() {
					ui.Dynamic(func() {
						saving := ks.saveBusy.Get()
						uikit.Button(button.Options{
							Label:          i18n.T("保存条目并写入密码库", "Save Entry to Vault"),
							Variant:        button.VariantPrimary,
							Size:           button.SizeMD,
							Loading:        saving,
							LoadingLabel:   i18n.T("正在加密保存…", "Saving…"),
							LoadingTooltip: i18n.T("正在加密写入 .kdbx 密码库文件…", "Writing encrypted .kdbx file…"),
							OnClick:        ks.commitActiveEntryEdits,
						})
					})

					uikit.DangerButtonSM(i18n.TFunc("删除条目", "Delete Entry"), func() {
						ks.requestDeleteEntry(ks.selEntryID.Peek())
					})

					ui.Spacer()
					ui.Text(func() string {
						u := ks.edUpdatedAt.Get()
						if u == "" {
							return ""
						}
						return i18n.T("更新于 ", "Updated ") + u
					}).Style(s.Font("monospace"), s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
			})
		})
	})
}

func generateStrongPass(length int) string {
	return generateStrongPassOpts(length, true)
}

func generateStrongPassOpts(length int, includeSymbols bool) string {
	const alphaNum = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789"
	const fullSet = alphaNum + "!@#$%^&*()-_=+"
	alphabet := alphaNum
	if includeSymbols {
		alphabet = fullSet
	}
	if length <= 0 {
		length = 24
	}
	out := make([]byte, length)
	maxIdx := big.NewInt(int64(len(alphabet)))
	for i := range out {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return ""
		}
		out[i] = alphabet[n.Int64()]
	}
	return string(out)
}
