// SPDX-License-Identifier: Apache-2.0
// SPDX-FileCopyrightText: The Pumi Authors

package main

import (
	"regexp"
	"slices"
	"strings"

	harnessv1alpha1 "getpumi.dev/pumi/api/gen/pumi/harness/v1alpha1"
	"getpumi.dev/pumi/internal/shared"
)

// archiveDir and changesDir are where OpenSpec keeps the archived changes and
// the changes (decision 0278).
const (
	changesDir = "openspec/changes/"
	archiveDir = changesDir + "archive/"
	specsDir   = "openspec/specs/"
)

// datePrefix is the date that the archive step puts before the name of a
// change in its archived folder.
var datePrefix = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// protectedPaths returns, sorted and without repeats, the paths of changes
// that match one of the patterns, leaving out the archive of the change named
// archived, when it names one (basic-checks BAS-002 and BAS-003). It refuses
// a pattern that the runner cannot read as a glob.
func protectedPaths(changes []shared.DiffTreeChange, patterns []string, archived string) ([]string, error) {
	for _, pattern := range patterns {
		if err := shared.CheckGlob(pattern); err != nil {
			return nil, err
		}
	}
	left := leftOutByArchive(changes, archived)
	protected := []string{}
	for _, c := range changes {
		if left[c.Path] {
			continue
		}
		ok, err := shared.MatchesAny(c.Path, patterns)
		if err != nil {
			return nil, err
		}
		if ok {
			protected = append(protected, c.Path)
		}
	}
	slices.Sort(protected)
	return slices.Compact(protected), nil
}

// nothingFinding is the finding of an implementation that changes nothing
// outside the plan's change (model-judgment JDG-011).
const nothingFinding = "The implementation changes nothing outside the plan's change: every changed path is in the change's own folder or is the archive step's work, " +
	"or nothing changed at all, so nothing shows that the code does what the change says."

// changesNothing reports whether every path of changes is under
// openspec/changes/<change>/, or is left out as the archive of the change named
// archived, which includes the files that the tree added to its archived
// folder (model-judgment JDG-011). With no change named, only the archive can
// leave a path out, and with no changes at all it reports true.
func changesNothing(changes []shared.DiffTreeChange, change, archived string) bool {
	left := leftOutByArchive(changes, archived)
	for _, c := range changes {
		if !plansOwnWork(c, change, archived, left) {
			return false
		}
	}
	return true
}

// plansOwnWork reports whether the change c is the plan's own work, which is never a
// change of the implementation and never outside the plan: a path in the
// folder of the change named change, or, when archived names the change, a
// path in left, the paths that its archive leaves out (see leftOutByArchive),
// or a file that the tree added (status A) to its archived folder; a file of
// an older archived folder of a change with the same name that the tree
// changes or deletes is not (plan-scope SCP-002). archivedFile takes a folder named
// "<date>-" for the empty name, so with no archived change only the change's
// folder counts.
func plansOwnWork(c shared.DiffTreeChange, change, archived string, left map[string]bool) bool {
	if left[c.Path] || inChange(c.Path, change) {
		return true
	}
	_, _, ok := archivedFile(c.Path, archived)
	return ok && archived != "" && c.Status == "A"
}

// inChange reports whether path is in the folder of the change named change,
// openspec/changes/<change>/. A change named archive has the folder where
// OpenSpec keeps the archived changes, which OpenSpec 2.2.0 lets a project
// with no archived change create, so a path in an archived folder,
// <date>-<name>, is not in that change's folder.
func inChange(path, change string) bool {
	rest, ok := strings.CutPrefix(path, changesDir+change+"/")
	if change == "" || !ok {
		return false
	}
	if changesDir+change+"/" == archiveDir {
		folder, _, inFolder := strings.Cut(rest, "/")
		const date = "2006-01-02"
		if inFolder && len(folder) > len(date)+1 && datePrefix.MatchString(folder[:len(date)]) && folder[len(date)] == '-' {
			return false
		}
	}
	return true
}

// leftOutByArchive returns the paths that the archive of the change named
// name leaves out of the protected changes: the living spec of each capability
// that the change's archived folder, added under openspec/changes/archive/
// with a date before the change's name, has a delta for, and the removal of
// each file of openspec/changes/<name>/ that the archived folder holds
// unchanged at the same path (basic-checks BAS-003, decision 0378). It returns
// none for a name that is empty, and for a name with a "/", which no archived
// folder has, because archivedFile ends the folder's name at the first "/".
func leftOutByArchive(changes []shared.DiffTreeChange, name string) map[string]bool {
	left := map[string]bool{}
	if name == "" {
		return left
	}
	folders := archivedFolders(changes, name)
	for _, files := range folders {
		for rel := range files {
			if capability, ok := deltaOf(rel); ok {
				left[specsDir+capability+"/spec.md"] = true
			}
		}
	}
	for _, c := range changes {
		rel, ok := strings.CutPrefix(c.Path, changesDir+name+"/")
		if c.Status == "D" && ok && heldUnchanged(folders, rel, c.OldObject) {
			left[c.Path] = true
		}
	}
	return left
}

// archivedFolders returns the files that each archived folder of the change
// name adds, by the folder's name, and in it by their path in the folder,
// with their objects.
func archivedFolders(changes []shared.DiffTreeChange, name string) map[string]map[string]string {
	folders := map[string]map[string]string{}
	for _, c := range changes {
		folder, rel, ok := archivedFile(c.Path, name)
		if c.Status != "A" || !ok {
			continue
		}
		if folders[folder] == nil {
			folders[folder] = map[string]string{}
		}
		folders[folder][rel] = c.NewObject
	}
	return folders
}

// heldUnchanged reports whether an archived folder of folders holds the file
// at the path rel with the object object.
func heldUnchanged(folders map[string]map[string]string, rel, object string) bool {
	for _, files := range folders {
		if held, ok := files[rel]; ok && held == object {
			return true
		}
	}
	return false
}

// archivedFile reports whether path is a file of an archived folder of the
// change name, <date>-<name> under openspec/changes/archive/, and returns the
// folder's name and the path of the file in it.
func archivedFile(path, name string) (folder, rel string, ok bool) {
	rest, ok := strings.CutPrefix(path, archiveDir)
	if !ok {
		return "", "", false
	}
	folder, rel, ok = strings.Cut(rest, "/")
	if !ok || len(folder) != len("2006-01-02-")+len(name) || !datePrefix.MatchString(folder[:len("2006-01-02")]) ||
		folder[len("2006-01-02")] != '-' || folder[len("2006-01-02-"):] != name {
		return "", "", false
	}
	return folder, rel, true
}

// deltaOf returns the capability of the delta spec at the path rel of an
// archived folder, specs/<capability>/spec.md.
func deltaOf(rel string) (string, bool) {
	segments := strings.Split(rel, "/")
	if len(segments) != 3 || segments[0] != "specs" || segments[2] != "spec.md" || segments[1] == "" {
		return "", false
	}
	return segments[1], true
}

// leftOutByPerson returns the paths of changes that a person's tree for the
// plan's tasks for a person changed, and that still have the object the
// person gave them (decision 0470, requirement PRS-005). A path that an agent
// changed again after the person is not left out.
func leftOutByPerson(changes []shared.DiffTreeChange, person []*harnessv1alpha1.PersonChange) map[string]bool {
	given := map[string]string{}
	for _, p := range person {
		given[p.GetPath()] = p.GetObject()
	}
	left := map[string]bool{}
	for _, c := range changes {
		if object, ok := given[c.Path]; ok && sameObject(object, c.NewObject) {
			left[c.Path] = true
		}
	}
	return left
}

// sameObject reports whether two object names name the same object, where a
// name of only zeros, whatever its length, is a path that the tree does not
// have.
func sameObject(a, b string) bool {
	return a == b || (allZeros(a) && allZeros(b))
}

// allZeros reports whether name is not empty and only zeros.
func allZeros(name string) bool {
	return name != "" && strings.Trim(name, "0") == ""
}
