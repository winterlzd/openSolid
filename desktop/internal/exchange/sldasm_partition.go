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
	// A named stream may belong to an already resolved instance. Only
	// unclaimed streams in older files can use geometry alone for matching.
	owners := swPartitionOwners(root.Users)
	named := map[string]string{}
	users := map[string]cad.Pose{}
	seen := map[string]bool{}
	for _, u := range root.Users {
		if u.Streams != "" {
			named[u.Reference] = u.cutKey(id)
		}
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
		part := s.readBodyPartition(data)
		if part == nil {
			continue
		}
		build := part.Rebuild()
		metrics := build.ImportedMetrics
		if build.Error != "" || metrics == nil || metrics.Solids != 1 || metrics.SurfaceFaces != 0 || metrics.Shells != 1 || len(build.Bodies) != 1 {
			continue
		}
		var hits []*SolidWorksOccurrence
		for _, item := range candidates {
			if want, explicit := named[item.displayPath]; explicit && want != key {
				continue
			}
			if owner, claimed := owners[key]; claimed && owner != item.displayPath {
				continue
			}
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

// Only the first section contains the complete body. Subsequent
// sections can contain change logs and must never become more parts.
func (s *swImport) readBodyPartition(data swRecord) *cad.Document {
	if len(data) < 36 {
		return nil
	}
	end := 4 + int(data.long(0))
	if end < 36 || end > len(data) || data.long(end-8) != 0 || data.long(end-4) != 0 {
		return nil
	}
	var a swArchive
	if a.addContext(s.ctx, "Contents/Config-0-Partition", data[:end]) != nil ||
		a.partConfiguration(cad.ProductStyle{}) != nil ||
		a.properties([2]string{"SW-Configuration Name", "Default"}) != nil {
		return nil
	}
	part, _, err := readSolidWorksPart(s.ctx, "body", "skip", "0", s.cache, a.write)
	if err != nil || part.Imported == nil || part.Imported.Parasolid == nil || len(part.Imported.Archive) > partLimit-s.archiveBytes {
		return nil
	}
	return part
}

// Reserve every named stream, including those in a multibody list. A
// binding that cannot be applied still precludes a geometric guess for
// a different occurrence. An empty owner denotes an ambiguous claim.
func swPartitionOwners(users []swUserComponent) map[string]string {
	owners := make(map[string]string)
	for _, u := range users {
		for _, name := range strings.FieldsFunc(u.Streams, func(r rune) bool {
			return r == '[' || r == ']' || r == ',' || r == ' ' || r == ';'
		}) {
			if !strings.HasPrefix(name, "Config-") || !strings.Contains(name, "_caBodyPartition_") {
				continue
			}
			key := "Attachments/" + name
			if _, dup := owners[key]; dup {
				owners[key] = ""
			} else {
				owners[key] = u.Reference
			}
		}
	}
	return owners
}

// An attachment is scoped to the active configuration and an occurrence,
// never to every instance of its external file. Ignore lists (partial
// multibody replacements), unrecognized stream names and stale frames.
func (u swUserComponent) cutKey(config string) string {
	value, _, ok := strings.Cut(u.Value, "]")
	if !ok || !strings.HasPrefix(value, "[") || !swConfigID(value[1:]) {
		return ""
	}
	prefix := "Config-" + config + "_caBodyPartition_"
	if !strings.HasPrefix(u.Streams, "["+prefix) || !strings.HasSuffix(u.Streams, "]") || len(u.Streams) != len(prefix)+18 {
		return ""
	}
	name := u.Streams[1 : len(u.Streams)-1]
	for _, ch := range name[len(prefix):] {
		if !(ch >= '0' && ch <= '9' || ch >= 'a' && ch <= 'f' || ch >= 'A' && ch <= 'F') {
			return ""
		}
	}
	return "Attachments/" + name
}

// Restore an explicitly bound subtraction even when the uncut external
// definition was resolved successfully. A closed, single-body attachment
// must be a strict subset of the external B-Rep in part-local coordinates.
func (s *swImport) restoreAssemblyCuts(scene *swScene, root *swAssemblyModel, nodes []cad.ImportedNode) error {
	if len(root.Users) == 0 || strings.Trim(root.Affected, " ,") == "" {
		return nil
	}
	affected := map[string]bool{}
	for _, file := range strings.Fields(strings.ReplaceAll(root.Affected, ",", " ")) {
		affected[file] = true
	}
	paths := map[string]*SolidWorksOccurrence{}
	for _, item := range s.report.Instances {
		if item.Parent != "" || item.Kind != "part" || item.displayModel == nil {
			continue
		}
		if _, dup := paths[item.displayPath]; dup {
			paths[item.displayPath] = nil
		} else {
			paths[item.displayPath] = item
		}
	}
	bound := map[*cad.SolidWorksInstance]*cad.ImportedNode{}
	for i := range nodes {
		if nodes[i].Part >= 0 {
			bound[nodes[i].SolidWorks] = &nodes[i]
		}
	}
	refs := map[string]int{}
	owners := swPartitionOwners(root.Users)
	for _, u := range root.Users {
		refs[u.Reference]++
	}
	id := s.report.ConfigurationID
	budget := partLimit
	for _, u := range root.Users {
		if err := s.ctx.Err(); err != nil {
			return err
		}
		key := u.cutKey(id)
		item := paths[u.Reference]
		if item == nil || item.Status != "loaded" || !affected[item.displayModel.FileID] || !strings.Contains(u.Streams, "_caBodyPartition_") {
			continue
		}
		s.report.UnverifiedCuts++
		node := bound[&item.Source]
		pose, err := swPose(u.Transform)
		if err != nil || node == nil || item.World == nil || !swSamePose(pose, *item.World) || refs[u.Reference] != 1 ||
			key == "" || scene.streams[key] == nil || owners[key] != u.Reference || len(s.parts) >= 256 || budget <= 0 {
			continue
		}
		original := s.parts[node.Part]
		before, reference, err := original.ExchangeData()
		if err != nil || before.Solids != 1 || before.SurfaceFaces != 0 || original.Parasolid == nil || len(original.Parasolid.HiddenSolids) != 0 {
			continue
		}
		data := scene.streams.read(key, budget)
		budget -= len(data)
		part := s.readBodyPartition(data)
		if part == nil {
			continue
		}
		body := part.Imported
		after, candidate, err := body.ExchangeData()
		if err != nil || after.Solids != 1 || after.SurfaceFaces != 0 || after.Volume >= before.Volume {
			continue
		}
		diff, err := comparePartsContext(s.ctx, &cad.ExactPlan{BRep: candidate}, &cad.ExactPlan{BRep: reference})
		if err != nil || !diff.VolumeConsistent || diff.Extra.Solids != 0 || diff.Missing.Volume <= diff.VolumeTolerance {
			continue
		}
		body.Name = original.Name
		body.Parasolid.Configuration, body.Parasolid.ConfigurationName = item.Source.ConfigurationID, item.Source.Configuration
		body.Parasolid.Material, body.Parasolid.MaterialDensity = original.Parasolid.Material, original.Parasolid.MaterialDensity
		node.Part = len(s.parts)
		s.parts = append(s.parts, body)
		s.archiveBytes += len(body.Archive)
		item.Status, item.Source.BodyPartition = "machined", true
		s.report.MachinedInstances++
		s.report.UnverifiedCuts--
	}
	return s.ctx.Err()
}
