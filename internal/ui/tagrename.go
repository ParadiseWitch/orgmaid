package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"orgmaid/internal/keys"
	"orgmaid/internal/store"
)

// The rename prompt is two questions in one bar: which tag, then what to call
// it. The field keeps its own prompt, so the bar can be laid out from the same
// numbers the tag editor uses.
const (
	tagRenameLabel   = "\uf02c 改名 | "
	tagRenameFrom    = "旧: "
	tagRenameTo      = "新: "
	tagRenameAskHint = " | ↑/↓ 选标签 Enter 下一步 Esc 取消"
)

// tagRename is the prompt that changes one tag everywhere in the journal: first
// the tag to change, then the name to give it. An empty new name deletes the tag
// from every item that carries it.
type tagRename struct {
	stage int // 0 asks which tag, 1 asks what to call it
	from  textinput.Model
	to    textinput.Model

	// seed is the text the stage's field opened with. The first character typed
	// replaces it, so the prompt never asks the reader to erase what it filled
	// in — "bug" plus "defect" would otherwise read "bugdefect".
	seed string

	// note is why the last Enter did not go through. It has to live on the
	// prompt: while the prompt is open it owns the status bar, so a message put
	// on the app's status line would never be seen.
	note string

	tag  string // the tag as the file spells it
	hits int    // items carrying it, counted before anything is changed
}

// field is the input the current stage reads.
func (r *tagRename) field() *textinput.Model {
	if r.stage == 0 {
		return &r.from
	}
	return &r.to
}

// seedField fills the current stage's field and remembers what it holds.
func (r *tagRename) seedField(value string) {
	f := r.field()
	f.SetValue(value)
	f.CursorEnd()
	r.seed = value
}

// startTagRename opens the prompt on the tags the row under the cursor carries,
// in the popup that lists them. A row without tags has nothing to rename, and
// says so instead of opening an empty question.
func (a *App) startTagRename() tea.Cmd {
	l := &a.log
	if l.rename != nil {
		return nil
	}
	if len(a.rowTags()) == 0 {
		a.status = "这一行没有标签，先把光标移到有标签的行"
		return nil
	}

	r := &tagRename{}
	r.from = textinput.New()
	r.from.Prompt = tagRenameFrom
	r.to = textinput.New()
	r.to.Prompt = tagRenameTo

	l.rename = r
	a.sizeRenameFields()
	l.tagComplete = tagComplete{}
	a.refreshTagComplete()
	return r.from.Focus()
}

// sizeRenameFields leaves the bar room for the label, the field's prompt and the
// hint of the stage it is on, so the keys stay visible on every terminal.
func (a *App) sizeRenameFields() {
	r := a.log.rename
	if r == nil {
		return
	}
	tail := lipgloss.Width(a.renameTail())
	width := max(8, a.width-lipgloss.Width(tagRenameLabel)-tail-lipgloss.Width(tagRenameFrom)-1)
	r.from.Width = width
	r.to.Width = width
}

// renameTail is what follows the field in the bar: the reason the last Enter was
// refused, or else the keys and the row count for the stage the prompt is on.
func (a *App) renameTail() string {
	r := a.log.rename
	if r == nil {
		return tagRenameAskHint
	}
	if r.note != "" {
		return " | " + r.note
	}
	if r.stage == 0 {
		return tagRenameAskHint
	}
	return fmt.Sprintf(" | 命中 %d 条，Enter 执行 Esc 取消", r.hits)
}

// updateTagRename handles a key in the rename prompt. Enter answers the current
// question — which tag, then what to call it — and Esc drops the whole thing, so
// nothing is written until the second Enter.
func (a *App) updateTagRename(k tea.KeyMsg) tea.Cmd {
	r := a.log.rename

	// Anything but Enter answers the complaint of the last one.
	if k.Type != tea.KeyEnter {
		r.note = ""
	}

	switch k.Type {
	case tea.KeyCtrlC:
		return tea.Quit
	case tea.KeyEsc:
		a.log.rename = nil
		a.log.tagComplete = tagComplete{}
		return nil
	case tea.KeyEnter:
		if r.stage == 0 {
			a.askRenameTarget()
			return nil
		}
		a.applyTagRename()
		return nil
	case tea.KeyTab:
		// Tab is the one key that takes a suggestion, on either question.
		a.acceptTagComplete()
		a.sizeRenameFields()
		return nil
	case tea.KeyUp:
		if a.stepTagChoice(-1) {
			a.sizeRenameFields()
			return nil
		}
	case tea.KeyDown:
		if a.stepTagChoice(1) {
			a.sizeRenameFields()
			return nil
		}
	}
	// A printable key answers the prefilled field rather than adding to it.
	if r.seed != "" {
		if _, ok := keys.SingleRune(k); ok && r.field().Value() == r.seed {
			r.field().SetValue("")
			r.field().CursorStart()
			r.seed = ""
		}
	}

	var cmd tea.Cmd
	*r.field(), cmd = r.field().Update(k)
	a.sizeRenameFields()
	a.refreshTagComplete()
	return cmd
}

// askRenameTarget moves from "which tag" to "what to call it". The first
// question is answered from the list above all: with nothing typed, Enter takes
// the candidate the arrows stand on, so the tag never has to be remembered — and
// a name the file does not carry is refused with the list still in front of the
// reader.
func (a *App) askRenameTarget() {
	r := a.log.rename

	// A name typed in full is the answer, spelling and all. Anything else means
	// the reader is still narrowing the list, so the highlighted tag is the
	// answer instead — which is what lets the question be answered with the
	// arrows alone.
	typed := strings.TrimSpace(r.from.Value())
	name, hits := a.countTag(typed)
	if hits == 0 {
		if picked, _, ok := a.tagPicked(); ok {
			typed = picked
			name, hits = a.countTag(typed)
		}
	}

	switch {
	case typed == "":
		r.note = "先选一个要改的标签"
		a.sizeRenameFields()
		return
	case hits == 0:
		r.note = "没有这个标签：" + typed + "（↑/↓ 从列表选）"
		a.sizeRenameFields()
		return
	}

	// The second question opens with what was typed, not with the file's own
	// spelling: typing "Bug" for a file that says "bug" is already answering the
	// second question, and replacing that with "bug" would throw the answer away
	// and read back as "no change".
	r.tag, r.hits = name, hits
	r.stage = 1
	r.seedField(typed)
	a.sizeRenameFields()
	a.log.tagComplete = tagComplete{}
	r.to.Focus()
}

// applyTagRename writes the change over the whole journal. An empty new name is
// a deletion. The same name again is refused, so Enter on an untouched field
// cannot be mistaken for a rename — but the comparison is exact, because a
// change of case is a change: "bug" to "Bug" is exactly what a reader means when
// they type it.
func (a *App) applyTagRename() {
	r := a.log.rename
	name := strings.TrimSpace(r.to.Value())

	switch {
	case name == r.tag:
		r.note = "标签没有变化，填个新名字或清空后回车删除"
		a.sizeRenameFields()
		return
	case strings.ContainsAny(name, " \t:"):
		r.note = "标签不能含空格或冒号"
		a.sizeRenameFields()
		return
	}

	changed := a.rewriteTag(r.tag, name)
	a.save()
	a.log.rename = nil
	a.log.tagComplete = tagComplete{}

	old := ":" + r.tag + ":"
	if name == "" {
		a.status = fmt.Sprintf("已删除标签 %s（%d 条）", old, changed)
		return
	}
	a.status = fmt.Sprintf("已把 %s 改为 :%s:（%d 条）", old, name, changed)
}

// countTag finds the tag as the file spells it and counts the items carrying it.
// The comparison ignores case, so a tag typed in another case still finds the
// rows, and the spelling the file already uses is what comes back.
func (a *App) countTag(name string) (string, int) {
	spelling, hits := "", 0
	for _, day := range a.journal().Days {
		for _, it := range day.Items {
			found := false
			for _, tag := range it.Tags {
				if !strings.EqualFold(tag, name) {
					continue
				}
				if spelling == "" {
					spelling = tag
				}
				found = true
			}
			if found {
				hits++
			}
		}
	}
	return spelling, hits
}

// rewriteTag replaces a tag on every item that carries it and reports how many
// items changed. An empty new name removes the tag; a name the item already has
// folds into the one it has instead of leaving two.
func (a *App) rewriteTag(old, name string) int {
	changed := 0
	for d := range a.journal().Days {
		for i := range a.journal().Days[d].Items {
			item := &a.journal().Days[d].Items[i]
			if !itemHasTag(item, old) {
				continue
			}

			seen := make(map[string]bool, len(item.Tags))
			tags := make([]string, 0, len(item.Tags))
			for _, tag := range item.Tags {
				if strings.EqualFold(tag, old) {
					tag = name
				}
				if tag == "" || seen[strings.ToLower(tag)] {
					continue
				}
				seen[strings.ToLower(tag)] = true
				tags = append(tags, tag)
			}
			item.Tags = tags
			changed++
		}
	}
	return changed
}

// itemHasTag reports whether the item carries the tag, ignoring case.
func itemHasTag(it *store.Item, name string) bool {
	for _, tag := range it.Tags {
		if strings.EqualFold(tag, name) {
			return true
		}
	}
	return false
}
