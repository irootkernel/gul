//go:build !native_gate_b || release || !darwin

package storage

import "github.com/rootkernel/gul/internal/engine"

func (s *Store) nativeM2D4NowNS() int64                                        { return 0 }
func (s *Store) nativeM2D4ObserveCommit(string, string, engine.Batch)          {}
func (s *Store) nativeM2D4ObserveActorGet(string, string, int64, int64, error) {}
