package main

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/irisbooks/iris/accounting"
	"github.com/irisbooks/iris/book"
)

// Posting is setting `status: posted` in a journal file. People do it from
// `iris view` (whose Post button runs promoteJournal against the source they
// reviewed) or the web app's approval; an assistant edits the file. Every
// check here also runs in `iris validate` and at the sync write boundary.

// promoteFailureKind says why a journal stayed a draft, for a caller that
// answers with more than text.
type promoteFailureKind int

const (
	promoteUnreadable promoteFailureKind = iota
	promoteStale
	promoteUnparsable
	promoteSealed
	promoteRefused
	promoteUnwritten
)

type promoteFailure struct {
	kind    promoteFailureKind
	message string
	err     error
}

// journalVariants parses a journal source into every reading of it that posting
// has to accept. They share one status, the source's.
type journalVariants func(rel string, source []byte) ([]book.Journal, error)

// promoteJournal is the local page's Post button. reviewed, when set, is the
// hash of the source a person read; anything else on disk is refused, so what
// gets posted is what they saw. It reports whether the journal changed: an
// already-posted one is left alone.
func promoteJournal(bookRoot, rel, reviewed string, parse journalVariants, closedFYs map[int]bool, bookFY, fiscalStartMonth, scale int, strict bool, lang string) (bool, *promoteFailure) {
	abs := filepath.Join(bookRoot, filepath.FromSlash(rel))
	source, err := os.ReadFile(abs)
	if err != nil {
		return false, &promoteFailure{kind: promoteUnreadable, message: fmt.Sprintf("read: %v", err), err: err}
	}
	if reviewed != "" && book.ContentSha(rel, source) != reviewed {
		return false, &promoteFailure{kind: promoteStale, message: "the source changed after it was reviewed"}
	}
	variants, err := parse(rel, source)
	if err != nil {
		return false, &promoteFailure{kind: promoteUnparsable, message: fmt.Sprintf("parse: %v", err), err: err}
	}
	for _, j := range variants {
		fy := book.FiscalYearForDate(j.Date.Time, fiscalStartMonth)
		if !closedFYs[fy] && bookFY > 0 && fy != bookFY && closedFYs[bookFY] {
			// The book's seal covers every journal in it, whatever the date:
			// the server refuses it under the book's seal.
			fy = bookFY
		}
		if closedFYs[fy] {
			return false, &promoteFailure{kind: promoteSealed, message: fmt.Sprintf("FY %d is sealed (closed period) — run `iris reopen` to amend it, then re-seal", fy)}
		}
	}
	if variants[0].Status == book.StatusPosted {
		return false, nil
	}
	for i := range variants {
		if err := book.PromoteToPosted(&variants[i]); err != nil {
			msg := err.Error()
			var pe *book.PromoteError
			if errors.As(err, &pe) {
				pe.Args = book.MessageAmountArgs(pe.Code, pe.Args, scale)
				msg = pe.Localize(lang)
			}
			return false, &promoteFailure{kind: promoteRefused, message: msg, err: err}
		}
	}
	if refusal := chartRefusal(bookRoot, variants, strict); refusal != nil {
		return false, &promoteFailure{kind: promoteRefused, message: refusal.Localize(lang), err: refusal}
	}
	if err := writePostedJournal(abs, rel, source); err != nil {
		return false, &promoteFailure{kind: promoteUnwritten, message: fmt.Sprintf("write: %v", err), err: err}
	}
	return true, nil
}

// chartRefusal is the first line of journals whose account the book refuses
// (unlistedAccountRefusal), by the chart on disk. An account `iris validate`
// refuses is one a sync refuses; posting it would leave a posted entry the
// cloud never takes. Like validate, a book whose chart can't be read is not
// judged.
func chartRefusal(bookRoot string, journals []book.Journal, strict bool) *book.PromoteError {
	chartFile, err := book.ParseChartFile(filepath.Join(bookRoot, book.FileChart))
	if err != nil {
		return nil
	}
	chart, err := accounting.NewChart(chartFile)
	if err != nil {
		return nil
	}
	for _, j := range journals {
		if refusal := unlistedAccountRefusal(j, chart, strict); refusal != nil {
			return refusal
		}
	}
	return nil
}

// unlistedAccountRefusal is the first line of j whose account the book
// refuses for not being in chart: any unlisted account when strict, else
// one accounting.UnlistedAccount refuses.
func unlistedAccountRefusal(j book.Journal, chart *accounting.Chart, strict bool) *book.PromoteError {
	if !strict {
		_, refusals := accounting.UnlistedAccounts(j, chart)
		if len(refusals) == 0 {
			return nil
		}
		return &book.PromoteError{Field: refusals[0].Field, Code: refusals[0].Code, Args: refusals[0].Args}
	}
	for i, line := range j.Lines {
		if line.Account != "" && chart.Lookup(line.Account) == nil {
			return &book.PromoteError{Field: fmt.Sprintf("lines[%d].account", i), Code: book.MsgAccountNotInChart, Args: map[string]any{"path": fmt.Sprintf("%q", line.Account)}}
		}
	}
	return nil
}

var errPostSourceChanged = errors.New("source changed while posting; retry with the current file")

// Posting changes lifecycle only. Keep the source document rather than
// serializing its typed projection, which drops unknown fields and comments.
func writePostedJournal(path, rel string, source []byte) error {
	doc, err := book.ParseDocument(rel, source)
	if err != nil {
		return err
	}
	updated, err := doc.Edit("", []byte("status: posted\n"), doc.Hash())
	if err != nil {
		return err
	}
	content, err := updated.Serialize()
	if err != nil {
		return err
	}
	current, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, source) {
		return errPostSourceChanged
	}
	return book.WriteTextFile(path, content)
}

// listDraftJournals walks journals/ and returns the book-relative
// paths of entries at status=draft, sorted for deterministic output.
// Files that fail to parse are returned separately, to be reported rather
// than skipped silently. Behind the `iris status` drafts line.
func listDraftJournals(bookRoot string, scale int, units book.Units) (drafts, unparseable []string, err error) {
	layout := book.NewLayout(bookRoot)
	walkErr := filepath.WalkDir(layout.Journals(), func(path string, d fs.DirEntry, werr error) error {
		if werr != nil {
			if errors.Is(werr, fs.ErrNotExist) {
				return nil
			}
			return werr
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && path != layout.Journals() {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".md") {
			return nil
		}
		rel, rerr := filepath.Rel(bookRoot, path)
		if rerr != nil {
			return rerr
		}
		rel = filepath.ToSlash(rel)
		j, perr := book.ParseJournalFile(path, scale, units)
		if perr != nil {
			unparseable = append(unparseable, rel)
			return nil
		}
		if j.Status == book.StatusDraft {
			drafts = append(drafts, rel)
		}
		return nil
	})
	if walkErr != nil {
		return nil, nil, walkErr
	}
	sort.Strings(drafts)
	sort.Strings(unparseable)
	return drafts, unparseable, nil
}

// viewPostRefusals are what the page says, in the book's vocabulary, when a
// post, a save or Complete can't go ahead.
var viewPostRefusals = map[string]map[string]string{
	"en": {
		"stale":        "This entry changed after you opened it. Review it again.",
		"syncing":      "A sync is running. Try again when it finishes.",
		"approval":     "This book is set to post in the web app.",
		"sealed":       "This fiscal year is closed. Reopen it to change this entry.",
		"posted":       "This entry is already posted.",
		"archive":      "This book is an archive and can't be changed.",
		"approvalEdit": "Posting approval is on for this book, so its posted entries can't be changed here.",
		"keepPosted":   "Saving keeps this entry posted. Keep its status as posted.",
		"notPosted":    "Only a posted entry needs a correction. Edit a draft directly.",
		"blank":        "Enter every amount, or choose Fill in to use the calculated ones.",
		"year":         "This date is outside the book's fiscal year.",
		"status":       "Posting is a separate step. Keep this entry's status as draft.",
		"correction":   "Corrects %s.",
		"newerBook":    "This book was set up by a newer iris. Update iris to change it here.",
		"newerJournal": "This entry was written by a newer iris. Update iris to change or post it here.",

		"newerBookWarning":     "%s: set up by a newer iris. Update iris; until then this page shows the book but doesn't change it.",
		"newerJournalsWarning": "%s: %d entries were written by a newer iris. Update iris to change or post them here.",

		"completeSeveral":    "Only one blank amount can be calculated. Leave just one blank.",
		"completeQuantity":   "A line that records a quantity needs its amount entered. Only plain amounts are calculated.",
		"completeUnbalanced": "Clear the amount you want calculated, or correct the amounts.",
		"completeZero":       "The other amounts already balance, so the blank amount would be zero. Remove that line, or correct the amounts.",
		"completeSide":       "The blank amount is on the wrong side to balance this entry. Switch that line between debit and credit.",
		"completeAccount":    "Choose an account for every line.",
		"completeNone":       "None of this book's packages can calculate this entry.",
		"completeConflict":   "This book's packages calculate this entry differently. Choose the one to use.",
		"completeOther":      "This entry can't be calculated: %s",
	},
	"ja": {
		"stale":        "開いた後でこの仕訳が変更されました。もう一度確認してください。",
		"syncing":      "同期の実行中です。終わってからもう一度お試しください。",
		"approval":     "この帳簿はWebアプリで記帳する設定です。",
		"sealed":       "この年度は締め済みです。この仕訳を変更するには再オープンしてください。",
		"posted":       "この仕訳はすでに記帳済です。",
		"archive":      "この帳簿はアーカイブのため変更できません。",
		"approvalEdit": "この帳簿は記帳承認がオンのため、記帳済の仕訳はここでは変更できません。",
		"keepPosted":   "保存しても記帳済のままです。ステータスは記帳済のままにしてください。",
		"notPosted":    "訂正仕訳は記帳済の仕訳に対して作成します。下書きはそのまま編集してください。",
		"blank":        "すべての金額を入力するか、「記入」で計算結果を入れてください。",
		"year":         "この日付は帳簿の会計年度の範囲外です。",
		"status":       "記帳は別の操作です。ステータスは下書きのままにしてください。",
		"correction":   "%s の訂正です。",
		"newerBook":    "この帳簿はより新しい iris で設定されています。ここで変更するには iris をアップデートしてください。",
		"newerJournal": "この仕訳はより新しい iris で書かれています。ここで変更・記帳するには iris をアップデートしてください。",

		"newerBookWarning":     "%s: より新しい iris で設定された帳簿です。iris をアップデートしてください。それまでこの画面では表示だけで、変更はできません。",
		"newerJournalsWarning": "%s: %d 件の仕訳がより新しい iris で書かれています。ここで変更・記帳するには iris をアップデートしてください。",

		"completeSeveral":    "計算できる空欄の金額は1つだけです。空欄を1つにしてください。",
		"completeQuantity":   "数量を記録した行には金額を入力してください。計算できるのは通常の金額だけです。",
		"completeUnbalanced": "計算させたい金額を空欄にするか、金額を修正してください。",
		"completeZero":       "ほかの金額だけで貸借が一致しているため、空欄の金額は0になります。その行を削除するか、金額を修正してください。",
		"completeSide":       "空欄の金額が、貸借を合わせるのとは反対の側にあります。その行の借方と貸方を切り替えてください。",
		"completeAccount":    "すべての行で勘定科目を選んでください。",
		"completeNone":       "この帳簿のパッケージには、この仕訳を計算できるものがありません。",
		"completeConflict":   "この帳簿のパッケージが、この仕訳を異なる結果に計算しました。使う方を選んでください。",
		"completeOther":      "この仕訳は計算できません: %s",
	},
}
