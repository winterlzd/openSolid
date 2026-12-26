package exchange

import (
	"math"
	"sort"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Assembly machining may save a Parasolid partition for just one body of
// one occurrence. Stream suffixes are opaque. Require the affected source
// file, an occurrence-specific body record with the saved world transform,
// and a unique geometric match for the entire part in its local frame.
func (s *swImport) matchBodyPartitions(scene *swScene, meshes map[*SolidWorksOccurrence]*cad.Mesh) map[*SolidWorksOccurrence]*cad.ImportedBody {
	if !s.report.HasAssemblyFeatures || s.report.Stale || !CanReadSolidWorksLocally() {
		return nil
	}
	id := s.report.ConfigurationID
	root, _, err := scene.tree.selectModel(id, "")
	if err != nil {
		return nil
	}
	affected := map[string]bool{}
	for _, file := range strings.Fields(strings.ReplaceAll(root.Affected, ",", " ")) {
		affected[file] = true
	}
	users := map[string]cad.Pose{}
	seen := map[string]bool{}
	for _, u := range root.Users {
		if seen[u.Reference] {
			delete(users, u.Reference)
			continue
		}
		seen[u.Reference] = true
		value, _, ok := strings.Cut(u.Value, "]")
		if !ok || !strings.HasPrefix(value, "[") || !swConfigID(value[1:]) {
			continue
		}
		if pose, err := swPose(u.Transform); err == nil {
			users[u.Reference] = pose
		}
	}
	var candidates []*SolidWorksOccurrence
	for _, item := range s.report.Instances {
		pose, ok := users[item.displayPath]
		if !ok || item.World == nil || item.Issue == "" || meshes[item] == nil || item.displayModel == nil || !affected[item.displayModel.FileID] {
			continue
		}
		consistent := true
		world := item.World.ToMat4()
		for i, v := range pose.ToMat4().M {
			if math.Abs(world.M[i]-v) > 1e-6 {
				consistent = false
				break
			}
		}
		if consistent {
			candidates = append(candidates, item)
		}
	}
	if len(candidates) == 0 || len(candidates) > 256-len(s.parts) {
		return nil
	}
	var keys []string
	for key := range scene.streams {
		if strings.HasPrefix(key, "Attachments/Config-"+id+"_caBodyPartition_") {
			keys = append(keys, key)
		}
	}
	if len(keys) > 256 {
		return nil
	}
	sort.Strings(keys)
	matched := map[*SolidWorksOccurrence]*cad.ImportedBody{}
	closed := map[*cad.Mesh]bool{}
	budget := partLimit
	for _, key := range keys {
		if s.ctx.Err() != nil {
			return nil
		}
		data := scene.streams.read(key, budget)
		budget -= len(data)
		// Subsequent sections are change logs, not additional part bodies.
		if len(data) < 36 {
			continue
		}
		end := 4 + int(data.long(0))
		if end < 36 || end > len(data) || data.long(end-8) != 0 || data.long(end-4) != 0 {
			continue
		}
		var a swArchive
		if a.add("Contents/Config-0-Partition", data[:end]) != nil || a.partConfiguration(cad.ProductStyle{}) != nil || a.properties([2]string{"SW-Configuration Name", "Default"}) != nil {
			continue
		}
		part, _, err := readSolidWorksPart(s.ctx, "body", "skip", "0", nil, a.write)
		if err != nil || part.Imported == nil || part.Imported.Parasolid == nil || len(part.Imported.Archive) > partLimit-s.archiveBytes {
			continue
		}
		build := part.Rebuild()
		metrics := build.ImportedMetrics
		if build.Error != "" || metrics == nil || metrics.Solids != 1 || metrics.SurfaceFaces != 0 || metrics.Shells != 1 || len(build.Bodies) != 1 {
			continue
		}
		var hits []*SolidWorksOccurrence
		for _, item := range candidates {
			mesh := meshes[item]
			if math.Abs(mesh.SignedVolume()/metrics.Volume-1) > .01 || math.Abs(mesh.Area()/metrics.Area-1) > .01 {
				continue
			}
			if _, seen := closed[mesh]; !seen {
				closed[mesh] = mesh.Weld(1e-5).SingleDisplayShell()
			}
			lo, hi := mesh.Bounds()
			if closed[mesh] && mesh.MatchesDisplaySurface(build.Bodies[0], min(.05, .002*hi.Sub(lo).Len())) {
				hits = append(hits, item)
			}
		}
		for _, item := range hits {
			if _, dup := matched[item]; dup || len(hits) != 1 {
				matched[item] = nil
				continue
			}
			body := part.Imported
			body.Name = item.displayModel.Name
			body.Parasolid.Configuration, body.Parasolid.ConfigurationName = item.Source.ConfigurationID, item.Source.Configuration
			s.archiveBytes += len(body.Archive)
			matched[item] = body
		}
	}
	return matched
}
