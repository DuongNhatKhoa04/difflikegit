package cli

import (
	"fmt"
	"os"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain/jsonx"
)

type jsonCmd struct{}

func (jsonCmd) Name() string    { return "json" }
func (jsonCmd) Summary() string { return "So sánh 2 file JSON theo từng trường (không cần repo)" }
func (jsonCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "json", "<a.json> <b.json> [--all]")
	all := fs.Bool("all", false, "liệt kê cả trường không đổi")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 2 {
		fs.Usage()
		return fmt.Errorf("cần 2 file JSON")
	}
	a, err := os.ReadFile(pos[0])
	if err != nil {
		return err
	}
	b, err := os.ReadFile(pos[1])
	if err != nil {
		return err
	}
	list, ok := jsonx.Diff(string(a), string(b))
	if *all {
		list, ok = jsonx.Fields(string(a), string(b))
	}
	if !ok {
		return fmt.Errorf("một trong hai file không phải JSON object/array hợp lệ")
	}
	counts := map[string]int{}
	for _, c := range list {
		counts[c.Op]++
		switch c.Op {
		case "add":
			fmt.Fprintf(ctx.Out, "+ %s = %s\n", c.Path, short(c.New))
		case "del":
			fmt.Fprintf(ctx.Out, "- %s = %s\n", c.Path, short(c.Old))
		case "mod":
			fmt.Fprintf(ctx.Out, "~ %s: %s → %s\n", c.Path, short(c.Old), short(c.New))
		default:
			fmt.Fprintf(ctx.Out, "  %s = %s\n", c.Path, short(c.New))
		}
	}
	fmt.Fprintf(ctx.Out, "\nTổng: %d sửa, %d thêm, %d bỏ\n", counts["mod"], counts["add"], counts["del"])
	return nil
}
