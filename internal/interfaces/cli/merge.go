package cli

import (
	"fmt"
	"strings"

	"github.com/duongnhatkhoa04/difflikegit/internal/domain/merge"
	"github.com/duongnhatkhoa04/difflikegit/internal/usecase"
)

type mergeCmd struct{}

func (mergeCmd) Name() string { return "merge" }
func (mergeCmd) Summary() string {
	return "Gộp branch hoặc file .db khác vào branch hiện tại (3 chiều, tới từng ô/JSON)"
}

func (mergeCmd) Run(ctx *Context, args []string) error {
	fs := newFlags(ctx, "merge", "<branch | file.db> [--base rev] [--ours|--theirs] | --status | --finish | --abort | --bases file.db")
	base := fs.String("base", "", "khi merge file: commit làm tổ tiên chung (mặc định tự gợi ý, 'none' = không có)")
	ours := fs.Bool("ours", false, "tự chọn phía hiện tại cho mọi conflict")
	theirs := fs.Bool("theirs", false, "tự chọn phía được merge cho mọi conflict")
	status := fs.Bool("status", false, "xem merge đang diễn ra")
	finish := fs.Bool("finish", false, "hoàn tất merge (khi đã giải quyết hết conflict)")
	abort := fs.Bool("abort", false, "huỷ merge")
	bases := fs.String("bases", "", "gợi ý tổ tiên chung cho một file .db")
	msg := fs.String("m", "", "message cho merge commit")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	svc, err := ctx.App.Merges()
	if err != nil {
		return err
	}
	switch {
	case *abort:
		if err := svc.Abort(); err != nil {
			return err
		}
		fmt.Fprintln(ctx.Out, "Đã huỷ merge. File DB không bị thay đổi.")
		return nil
	case *bases != "":
		cands, err := svc.SuggestBases(*bases, 10)
		if err != nil {
			return err
		}
		for _, c := range cands {
			fmt.Fprintf(ctx.Out, "%s  điểm %-7d %s\n", c.Commit.ID.Short(), c.Score, firstLine(c.Commit.Message))
		}
		return nil
	case *status:
		return printMerge(ctx, svc)
	case *finish:
		return finishMerge(ctx, svc, *msg)
	}
	if len(pos) != 1 {
		fs.Usage()
		return fmt.Errorf("cần branch hoặc file .db để merge")
	}
	target := pos[0]
	if strings.HasSuffix(strings.ToLower(target), ".db") || strings.HasSuffix(strings.ToLower(target), ".sqlite") {
		target = "file:" + mustAbs(target)
	}
	out, err := svc.StartMerge(target, *base, "")
	if err != nil {
		return err
	}
	switch out.Status {
	case "up_to_date":
		fmt.Fprintln(ctx.Out, "Đã cập nhật — không có gì để merge.")
		return nil
	case "fast_forward":
		fmt.Fprintln(ctx.Out, "Fast-forward: đã cập nhật file DB theo", pos[0])
		return nil
	}
	if *ours || *theirs {
		choice := "ours"
		if *theirs {
			choice = "theirs"
		}
		n, err := svc.ResolveAll(choice, "")
		if err != nil {
			return err
		}
		fmt.Fprintf(ctx.Out, "Đã tự giải quyết %d conflict theo %s\n", n, choice)
	}
	if err := printMerge(ctx, svc); err != nil {
		return err
	}
	if v, err := svc.View(false); err == nil && v.Unresolved == 0 {
		return finishMerge(ctx, svc, *msg)
	}
	fmt.Fprintln(ctx.Out, "\nGiải quyết conflict trong giao diện web (`dbgit ui`) rồi chạy `dbgit merge --finish`,")
	fmt.Fprintln(ctx.Out, "hoặc `dbgit merge --abort` để huỷ.")
	return nil
}

func printMerge(ctx *Context, svc *usecase.MergeService) error {
	v, err := svc.View(false)
	if err != nil {
		return err
	}
	fmt.Fprintf(ctx.Out, "Merge %s → %s\nTổ tiên chung: %s\n", v.TheirsLabel, v.Branch, v.BaseLabel)
	fmt.Fprintf(ctx.Out, "Tự động: %d dòng từ %s, %d ô gộp, %d ô JSON gộp theo key\n",
		v.Stats.FromTheirs, v.TheirsLabel, v.Stats.CellMerged, v.Stats.JSONMerged)
	fmt.Fprintf(ctx.Out, "Conflict: %d (chưa giải quyết %d)\n", v.Total, v.Unresolved)
	for i, c := range v.Conflicts {
		if i == 30 {
			fmt.Fprintf(ctx.Out, "  … và %d conflict khác\n", len(v.Conflicts)-30)
			break
		}
		state := "  "
		if c.Resolution != nil {
			state = "✓ "
		}
		switch c.Kind {
		case merge.CellConflict:
			fmt.Fprintf(ctx.Out, "%s%s [%s].%s: ours=%s theirs=%s\n", state, c.Table, c.Key, c.Column, short(disp(c.Ours)), short(disp(c.Theirs)))
		case merge.DeleteModify:
			fmt.Fprintf(ctx.Out, "%s%s [%s]: một bên xoá, bên kia sửa\n", state, c.Table, c.Key)
		case merge.AddAdd:
			fmt.Fprintf(ctx.Out, "%s%s [%s]: cả hai bên thêm cùng khoá với nội dung khác\n", state, c.Table, c.Key)
		default:
			fmt.Fprintf(ctx.Out, "%s%s: %s\n", state, c.Table, c.Kind)
		}
	}
	return nil
}

func finishMerge(ctx *Context, svc *usecase.MergeService, msg string) error {
	c, backup, err := svc.Finish(msg, "")
	if err != nil {
		return err
	}
	fmt.Fprintf(ctx.Out, "Đã merge: commit %s · +%d ~%d -%d\n", c.ID.Short(), c.Stats.Added, c.Stats.Modified, c.Stats.Removed)
	if backup != "" {
		fmt.Fprintf(ctx.Out, "Bản sao lưu trước khi ghi: %s\n", backup)
	}
	return nil
}
