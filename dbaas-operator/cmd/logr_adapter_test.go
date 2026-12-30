/*
Copyright 2026.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package main

import (
	"errors"
	"testing"

	"github.com/go-logr/logr"
	"github.com/netcracker/qubership-core-lib-go/v3/logging"
)

type capturedLine struct {
	level logging.Lvl
	msg   string
}

type capturedLog struct {
	logging.Logger
	lines []capturedLine
}

// GetLogger hands out one instance per name, so a test takes its own: a shared
// one would carry this format into every other test's output.
func captureLog(t *testing.T, level logging.Lvl) *capturedLog {
	t.Helper()
	l := &capturedLog{Logger: logging.GetLogger(t.Name())}
	l.SetLevel(level)
	l.SetLogFormat(func(r *logging.Record) []byte {
		l.lines = append(l.lines, capturedLine{level: r.Lvl, msg: r.Message})
		return nil
	})
	return l
}

func TestLogrAdapterEnabled(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		level     logging.Lvl
		verbosity int
		want      bool
	}{
		{name: "info is always enabled", level: logging.LvlInfo, verbosity: 0, want: true},
		{name: "debug at the cap", level: logging.LvlDebug, verbosity: maxDebugVerbosity, want: true},
		{name: "debug above the cap", level: logging.LvlDebug, verbosity: maxDebugVerbosity + 1, want: false},
		{name: "debug dropped at info level", level: logging.LvlInfo, verbosity: 1, want: false},
		{name: "workqueue snapshots dropped", level: logging.LvlDebug, verbosity: 5, want: false},
		{name: "body dumps dropped", level: logging.LvlDebug, verbosity: 8, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := &logrAdapter{logger: captureLog(t, tt.level)}
			if got := a.Enabled(tt.verbosity); got != tt.want {
				t.Errorf("Enabled(%d) = %v, want %v", tt.verbosity, got, tt.want)
			}
		})
	}
}

func TestLogrAdapterRoutesLevels(t *testing.T) {
	t.Parallel()

	logger := captureLog(t, logging.LvlDebug)
	l := logr.New(&logrAdapter{logger: logger, name: "dbaas-operator"})

	l.Info("Manager started")
	l.V(2).Info("Reconciled", "kind", "PhysicalDatabase")
	l.V(8).Info("Response Body", "body", "k8s")

	want := []capturedLine{
		{level: logging.LvlInfo, msg: "Manager started"},
		{level: logging.LvlDebug, msg: "Reconciled kind=PhysicalDatabase"},
	}
	if len(logger.lines) != len(want) {
		t.Fatalf("written lines = %v, want %v", logger.lines, want)
	}
	for i := range want {
		if logger.lines[i] != want[i] {
			t.Errorf("line %d = %v, want %v", i, logger.lines[i], want[i])
		}
	}
}

func TestLogrAdapterReportsErrors(t *testing.T) {
	t.Parallel()

	logger := captureLog(t, logging.LvlInfo)
	a := &logrAdapter{logger: logger, name: "dbaas-operator"}

	a.Error(errors.New("boom"), "Failed to reconcile", "kind", "PhysicalDatabase")

	want := capturedLine{level: logging.LvlError, msg: "Failed to reconcile kind=PhysicalDatabase: boom"}
	if len(logger.lines) != 1 || logger.lines[0] != want {
		t.Errorf("written lines = %v, want [%v]", logger.lines, want)
	}
}

func TestLogrAdapterWithValuesFormatsFields(t *testing.T) {
	t.Parallel()

	logger := captureLog(t, logging.LvlDebug)
	a := &logrAdapter{logger: logger, name: "dbaas-operator"}

	a.WithValues("lock", "dbaas-ci-1/lease").(*logrAdapter).Info(1, "Renewed")

	want := capturedLine{level: logging.LvlDebug, msg: "Renewed lock=dbaas-ci-1/lease"}
	if len(logger.lines) != 1 || logger.lines[0] != want {
		t.Errorf("written lines = %v, want [%v]", logger.lines, want)
	}
}
