package desktop

import (
	"context"
	"errors"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// WailsLibraryPicker belongs to the core started by this desktop process.
type WailsLibraryPicker struct{ modal sync.Mutex }

func (p *WailsLibraryPicker) PickLibraryFolder(ctx context.Context) (string, error) {
	return p.pick(ctx, func(app *application.App) (string, error) {
		return app.Dialog.OpenFile().CanChooseFiles(false).CanChooseDirectories(true).
			CanCreateDirectories(false).SetTitle("Haeryong에 가져올 폴더 선택").PromptForSingleSelection()
	})
}

func (p *WailsLibraryPicker) PickLibrarySave(ctx context.Context, name string) (string, error) {
	return p.pick(ctx, func(app *application.App) (string, error) {
		return app.Dialog.SaveFile().SetMessage("Haeryong 파일 저장").SetFilename(name).
			CanCreateDirectories(true).PromptForSingleSelection()
	})
}

func (p *WailsLibraryPicker) pick(ctx context.Context, prompt func(*application.App) (string, error)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	app := application.Get()
	if app == nil || app.Dialog == nil || !p.modal.TryLock() {
		return "", errors.New("native library picker unavailable")
	}
	type choice struct {
		path string
		err  error
	}
	done := make(chan choice, 1)
	go func() {
		defer p.modal.Unlock()
		if ctx.Err() != nil {
			return
		}
		selected, err := prompt(app)
		if ctx.Err() == nil {
			done <- choice{selected, err}
		}
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case selected := <-done:
		return selected.path, selected.err
	}
}
