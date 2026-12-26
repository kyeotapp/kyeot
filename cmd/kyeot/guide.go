package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/kyeotapp/kyeot/internal/guide"
	"github.com/kyeotapp/kyeot/internal/uicatalog"
)

// runGuide prints one agent page as the server's GET /guide serves it, without starting a server or touching the data folder.
func runGuide(args []string, out io.Writer) error {
	if len(args) > 1 {
		return errors.New(tr("쓰는 법: kyeot guide [쪽]"))
	}
	name := guide.Start
	if len(args) == 1 {
		name = args[0]
	}
	var text string
	var err error
	if comp, ok := strings.CutPrefix(name, "component/"); ok {
		text, err = guide.ComponentCard(uicatalog.Raw, comp, guide.WS)
	} else if id, ok := strings.CutPrefix(name, "template/"); ok {
		text, err = guide.TemplateCard(id, guide.WS)
	} else {
		text, err = guide.Page(name, guide.WS)
	}
	if errors.Is(err, guide.ErrNotFound) {
		return fmt.Errorf(tr("없는 쪽이다: %s. 있는 쪽: %s"), name, strings.Join(guide.Pages(), ", "))
	}
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, text)
	return err
}
