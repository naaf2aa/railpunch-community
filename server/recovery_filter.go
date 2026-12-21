package main

import (
	"path/filepath"
	"strings"
)

// Git 최상위 폴더 기준 경로와 프로젝트 기준 등급 표시를 실제 절대 경로로 맞춘다.
type recoveryExclude func(string) bool

func (s *Server) recoveryFilter(dir, project string) recoveryExclude {
	canonical := func(p string) string {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			p = real
		}
		return strings.ToLower(filepath.Clean(p))
	}
	root := canonical(dir)
	protected := s.sensitiveRoots()
	for i := range protected {
		protected[i] = strings.ToLower(protected[i])
	}
	for _, mark := range s.pii.codexPathMarks(project) {
		protected = append(protected, filepath.Join(root, strings.ToLower(mark.Target)))
	}
	return func(name string) bool {
		p := strings.ToLower(filepath.Clean(name))
		if sensitiveName(p) || (p != root && !inside(root, p)) {
			return true
		}
		for _, blocked := range protected {
			if p == blocked || inside(blocked, p) {
				return true
			}
		}
		return false
	}
}

func recoveryExcluded(top, rel string, filters []recoveryExclude) bool {
	if sensitiveName(rel) {
		return true
	}
	for _, exclude := range filters {
		if exclude != nil && exclude(filepath.Join(top, filepath.FromSlash(rel))) {
			return true
		}
	}
	return false
}
