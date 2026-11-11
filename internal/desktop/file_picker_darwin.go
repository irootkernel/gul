package desktop

import (
	"context"
	"errors"

	"github.com/rootkernel/gul/internal/settings"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// WailsFilePicker keeps selected native paths inside the host process.
type WailsFilePicker struct{}

var _ settings.Picker = WailsFilePicker{}

func (WailsFilePicker) PickFile(ctx context.Context, kind string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	app := application.Get()
	if app == nil || app.Dialog == nil {
		return "", settings.ErrUnavailable
	}
	title := "Dolgorae 실행 파일 선택"
	if kind == "provisioning" {
		title = "준비된 Markdown Role·정책 캡처 선택"
	} else if kind == "controller" {
		title = "Gul 전용 보관함의 준비된 Controller 선택"
	} else if kind != "executable" {
		return "", settings.ErrUnavailable
	}
	selected, err := app.Dialog.OpenFile().CanChooseFiles(true).CanChooseDirectories(false).
		CanCreateDirectories(false).SetTitle(title).PromptForSingleSelection()
	if err != nil {
		return "", errors.New("host file selection unavailable")
	}
	if selected == "" {
		return "", settings.ErrCancelled
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	return selected, nil
}
