// Package settings coordinates host-local settings and Dolgorae v2 driver profiles.
package settings

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/rootkernel/gul/internal/config"
	"github.com/rootkernel/gul/internal/dolgoraev2"
)

var (
	ErrUnavailable   = errors.New("Gul setup unavailable")
	ErrSetupRequired = errors.New("Gul host setup required")
	ErrCancelled     = errors.New("host selection cancelled")
)

// ValidationError identifies a rejected Settings field with a closed safe reason code.
type ValidationError struct {
	Field string
	Code  string
	Cause error
}

func (e *ValidationError) Error() string {
	if e == nil {
		return config.ErrInvalid.Error()
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	if e.Field != "" && e.Code != "" {
		return "invalid settings (" + e.Field + ": " + e.Code + ")"
	}
	if e.Code != "" {
		return "invalid settings (" + e.Code + ")"
	}
	return "invalid settings"
}

func (e *ValidationError) Unwrap() error {
	if e != nil && e.Cause != nil {
		return e.Cause
	}
	return config.ErrInvalid
}

func (e *ValidationError) Is(target error) bool {
	return target == config.ErrInvalid
}

type Picker interface {
	PickFile(context.Context, string) (string, error)
}

type Model struct {
	ID      string
	Default bool
	Efforts []string
}

type Profile struct {
	Name       string
	Version    string
	Available  bool
	Unverified bool
	Models     []Model
}

type Service struct {
	Store        *config.Store
	Effective    config.Record
	Explicit     map[string]bool
	Picker       Picker
	Manager      *dolgoraev2.Manager
	Capabilities func(ctx context.Context, refresh bool) (*dolgoraev2.Capabilities, error)

	mu     sync.Mutex
	modeMu sync.Mutex
}

func (s *Service) ActiveHost() config.Record {
	if s == nil {
		return config.Record{}
	}
	if s.Store != nil {
		if saved, err := s.Store.Get(); err == nil {
			return s.ActiveHostFor(saved)
		}
	}
	return s.Effective
}

func (s *Service) ActiveHostFor(saved config.Record) config.Record {
	if s == nil {
		return saved
	}
	active := config.Effective(saved, s.Effective, s.Explicit)
	active.Port = s.Effective.Port
	active.TailnetHost = s.Effective.TailnetHost
	active.DolgoraeExecutable = s.Effective.DolgoraeExecutable
	active.DolgoraeSocket = s.Effective.DolgoraeSocket
	if s.Manager != nil && s.Manager.SocketPath() != "" {
		active.DolgoraeSocket = s.Manager.SocketPath()
	}
	enabled, autoStart := s.DolgoraeMode()
	active.DolgoraeEnabled, active.DolgoraeAutoStart = &enabled, &autoStart
	return active
}

func (s *Service) DolgoraeMode() (enabled, autoStart bool) {
	if s.Manager != nil {
		return s.Manager.Mode()
	}
	return s.Effective.DolgoraeMode()
}

func (s *Service) HostSnapshot() (saved, active config.Record, err error) {
	s.modeMu.Lock()
	defer s.modeMu.Unlock()
	saved, err = s.Store.Get()
	if err == nil {
		active = s.ActiveHostFor(saved)
	}
	return
}

func (s *Service) Update(expectedRev uint64, applyMode bool, change func(*config.Record) error) error {
	s.modeMu.Lock()
	defer s.modeMu.Unlock()
	saved, err := s.Store.Update(expectedRev, change)
	if err == nil && applyMode && s.Manager != nil {
		s.Manager.SetMode(saved.DolgoraeMode())
	}
	return err
}

func (s *Service) Profiles(ctx context.Context, refresh bool) ([]Profile, bool, error) {
	if s == nil {
		return nil, true, ErrUnavailable
	}
	if enabled, _ := s.DolgoraeMode(); !enabled {
		return nil, false, dolgoraev2.ErrDisabled
	}
	if s.Capabilities == nil {
		return nil, true, ErrUnavailable
	}
	caps, err := s.Capabilities(ctx, refresh)
	if err != nil || caps == nil {
		return nil, true, ErrUnavailable
	}
	out := make([]Profile, 0, len(caps.Drivers))
	for _, d := range caps.Drivers {
		ver := ""
		if d.CLIVersion != nil {
			ver = *d.CLIVersion
		}
		p := Profile{
			Name:      d.DriverID,
			Version:   ver,
			Available: d.Available,
		}
		for i, m := range d.Models {
			p.Models = append(p.Models, Model{
				ID:      m.ID,
				Default: i == 0,
				Efforts: slices.Clone(m.Efforts),
			})
		}
		out = append(out, p)
	}
	return out, false, nil
}

// ResolveDefaults reconciles saved defaults against live Dolgorae v2 drivers.
func ResolveDefaults(saved config.Defaults, profiles []Profile) (config.Defaults, bool) {
	out := saved
	if len(profiles) == 0 {
		return out, false
	}
	var chosen *Profile
	for i := range profiles {
		if profiles[i].Name == saved.Profile && profiles[i].Available {
			chosen = &profiles[i]
			break
		}
	}
	if chosen == nil {
		for i := range profiles {
			if profiles[i].Available {
				chosen = &profiles[i]
				break
			}
		}
	}
	if chosen == nil {
		chosen = &profiles[0]
	}
	out.Profile = chosen.Name
	if len(chosen.Models) > 0 {
		var chosenModel *Model
		for i := range chosen.Models {
			if chosen.Models[i].ID == saved.Model {
				chosenModel = &chosen.Models[i]
				break
			}
		}
		if chosenModel == nil {
			chosenModel = &chosen.Models[0]
		}
		out.Model = chosenModel.ID
		if len(chosenModel.Efforts) > 0 && !slices.Contains(chosenModel.Efforts, out.Effort) {
			out.Effort = chosenModel.Efforts[0]
		}
	}
	if out.Policy == "" {
		out.Policy = "interactive"
	}
	return out, true
}

func (s *Service) ChooseHostFile(ctx context.Context, kind string, expectedRev uint64) (config.Record, error) {
	if s == nil || s.Store == nil || s.Picker == nil {
		return config.Record{}, ErrUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	saved, err := s.Store.Get()
	if err != nil {
		return config.Record{}, err
	}
	if saved.Revision != expectedRev {
		return config.Record{}, config.ErrConflict
	}
	picked, err := s.Picker.PickFile(ctx, kind)
	if err != nil {
		return config.Record{}, err
	}
	if picked == "" {
		return config.Record{}, ErrCancelled
	}
	return s.Store.Update(expectedRev, func(r *config.Record) error {
		switch kind {
		case "executable":
			r.DolgoraeExecutable = picked
		default:
			return &ValidationError{Field: "kind", Code: "invalid_host_file_kind"}
		}
		return nil
	})
}

func (s *Service) CompleteSetup(ctx context.Context, expectedRev uint64) (config.Record, error) {
	if s == nil || s.Store == nil {
		return config.Record{}, ErrUnavailable
	}
	return s.Store.Update(expectedRev, func(r *config.Record) error {
		r.SetupComplete = true
		return nil
	})
}
