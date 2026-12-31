package main

import (
	"cmp"
	"slices"
)

// faceSample is one face embedding input to DBSCAN clustering.
type faceSample struct {
	FaceID        string
	PersonID      string // non-empty if already assigned to a person
	Embedding     []float32
	TakenAtUnix   int64 // optional UTC unix timestamp when photo was taken
	BirthDateUnix int64 // optional UTC unix timestamp of assigned person's birth date
}

// faceClusterResult is a grouped set of faces belonging to one person.
type faceClusterResult struct {
	PersonID string // existing person_id when matched, empty for a brand-new person
	FaceIDs  []string
}

// clusterFacesDBSCAN groups unassigned faces into existing named people (by
// centroid cosine distance <= maxDistance) and clusters remaining faces via
// DBSCAN with cosine distance (ported from Immich's facial recognition logic:
// default maxDistance=0.5, minFaces=3).
func clusterFacesDBSCAN(samples []faceSample, maxDistance float32, minFaces int) []faceClusterResult {
	if maxDistance <= 0 {
		maxDistance = 0.5
	}
	if minFaces <= 0 {
		minFaces = 3
	}

	// Normalize all embeddings and build existing person centroids + birth dates.
	type normFace struct {
		faceID      string
		vec         []float32
		takenAtUnix int64
	}
	personVecs := make(map[string][][]float32)
	personBirth := make(map[string]int64)
	var unassigned []normFace
	for _, s := range samples {
		if len(s.Embedding) == 0 {
			continue
		}
		nv := l2Normalize(s.Embedding)
		if s.PersonID != "" {
			personVecs[s.PersonID] = append(personVecs[s.PersonID], nv)
			if s.BirthDateUnix != 0 && personBirth[s.PersonID] == 0 {
				personBirth[s.PersonID] = s.BirthDateUnix
			}
		} else {
			unassigned = append(unassigned, normFace{faceID: s.FaceID, vec: nv, takenAtUnix: s.TakenAtUnix})
		}
	}

	centroids := make(map[string][]float32, len(personVecs))
	for pid, vecs := range personVecs {
		dim := len(vecs[0])
		mean := make([]float32, dim)
		for _, v := range vecs {
			for i := range dim {
				mean[i] += v[i]
			}
		}
		centroids[pid] = l2Normalize(mean)
	}

	// Step 1: Match unassigned faces to existing people whose centroid is within
	// maxDistance, skipping people whose recorded birth date is >1 year after
	// the photo's capture time (prevents merging parents into a baby's cluster).
	const birthGraceSec int64 = 365 * 24 * 3600
	assignedToExisting := make(map[string][]string)
	var remaining []normFace
	for _, u := range unassigned {
		bestPID := ""
		bestDist := maxDistance + 1
		for pid, cent := range centroids {
			if len(cent) != len(u.vec) {
				continue
			}
			if bd := personBirth[pid]; bd != 0 && u.takenAtUnix != 0 && u.takenAtUnix < bd-birthGraceSec {
				continue
			}
			d := cosineDistance(u.vec, cent)
			if d <= maxDistance && d < bestDist {
				bestDist = d
				bestPID = pid
			}
		}
		if bestPID != "" {
			assignedToExisting[bestPID] = append(assignedToExisting[bestPID], u.faceID)
		} else {
			remaining = append(remaining, u)
		}
	}

	var results []faceClusterResult
	for pid, fids := range assignedToExisting {
		slices.Sort(fids)
		results = append(results, faceClusterResult{PersonID: pid, FaceIDs: fids})
	}

	// Step 2: Run DBSCAN over remaining unassigned faces.
	n := len(remaining)
	visited := make([]bool, n)
	clusterID := make([]int, n) // 0 = unassigned/noise, >0 = cluster index
	nextCluster := 0

	regionQuery := func(idx int) []int {
		var neighbors []int
		vi := remaining[idx].vec
		for j := range n {
			if len(remaining[j].vec) == len(vi) && cosineDistance(vi, remaining[j].vec) <= maxDistance {
				neighbors = append(neighbors, j)
			}
		}
		return neighbors
	}

	for i := range n {
		if visited[i] {
			continue
		}
		visited[i] = true
		neighbors := regionQuery(i)
		if len(neighbors) < minFaces {
			continue // noise point (may later be absorbed as border point)
		}
		nextCluster++
		cid := nextCluster
		clusterID[i] = cid
		queue := slices.Clone(neighbors)
		inQueue := make(map[int]bool, len(queue))
		for _, q := range queue {
			inQueue[q] = true
		}
		for head := 0; head < len(queue); head++ {
			cur := queue[head]
			if !visited[cur] {
				visited[cur] = true
				curNeighbors := regionQuery(cur)
				if len(curNeighbors) >= minFaces {
					for _, nb := range curNeighbors {
						if !inQueue[nb] {
							inQueue[nb] = true
							queue = append(queue, nb)
						}
					}
				}
			}
			if clusterID[cur] == 0 {
				clusterID[cur] = cid
			}
		}
	}

	newClusters := make(map[int][]string)
	for i, cid := range clusterID {
		if cid > 0 {
			newClusters[cid] = append(newClusters[cid], remaining[i].faceID)
		}
	}
	for _, fids := range newClusters {
		if len(fids) >= minFaces {
			slices.Sort(fids)
			results = append(results, faceClusterResult{FaceIDs: fids})
		}
	}
	slices.SortFunc(results, func(a, b faceClusterResult) int {
		if c := cmp.Compare(a.PersonID, b.PersonID); c != 0 {
			return c
		}
		if len(a.FaceIDs) == 0 || len(b.FaceIDs) == 0 {
			return cmp.Compare(len(a.FaceIDs), len(b.FaceIDs))
		}
		return cmp.Compare(a.FaceIDs[0], b.FaceIDs[0])
	})
	return results
}

func cosineDistance(a, b []float32) float32 {
	var dot float32
	for i := range a {
		dot += a[i] * b[i]
	}
	d := 1.0 - dot
	if d < 0 {
		return 0
	}
	return d
}
