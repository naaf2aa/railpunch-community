//go:build windows

package main

import "runtime"

// Windows: 아직 재지 않는다(코어 수만). 지표가 비면 상태는 ok로 보인다.
func probeSystem(paths []string) sysSample { return sysSample{Cores: runtime.NumCPU()} }
