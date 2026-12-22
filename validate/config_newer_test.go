package validate

import (
	"errors"
	"testing"

	"github.com/irisbooks/iris/book"
	"github.com/irisbooks/iris/book/bookmsg"
)

func TestBookConfigFromANewerIrisIsRefused(t *testing.T) {
	body := "schema_version: 2\nname: Book\nregion: JP\ncurrency: JPY\nfiscal_start_month: 1\n"
	_, err := validateBookConfig(book.FileBook, []byte(body))
	var invalid *Error
	if !errors.As(err, &invalid) {
		t.Fatal("accepted a book.yaml a newer iris wrote", err)
	}
	for _, issue := range invalid.Issues {
		if issue.MsgCode == bookmsg.SchemaVersionFuture {
			return
		}
	}
	t.Fatal("no schema_version issue", invalid.Issues)
}
