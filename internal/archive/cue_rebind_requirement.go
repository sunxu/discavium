package archive

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// A pending FILE choice is review state, not authorization or sampling proof.
// It is carried in the immutable creation receipt even when registration has no
// release or audio relations. No schema change or mutation of historical receipts.
type CUERebindRequirement struct {
	CUE       UngroupedSource `json:"cue"`
	CUESHA256 string          `json:"cue_sha256"`
	Files     []int           `json:"files"`
}

func validRebindIndexes(files []int, count int) bool {
	prior := -1
	for _, i := range files {
		if i <= prior || i >= count {
			return false
		}
		prior = i
	}
	return len(files) > 0
}

func validateCUERebindRequirements(sources []UngroupedSource, requirements []CUERebindRequirement) error {
	if len(requirements) > len(sources) {
		return ErrInvalidReleaseData
	}
	seen := make(map[UngroupedSource]bool)
	for _, r := range requirements {
		if seen[r.CUE] || !slices.Contains(sources, r.CUE) || !validCUEDigest(r.CUESHA256) || !validRebindIndexes(r.Files, 99) {
			return ErrInvalidReleaseData
		}
		seen[r.CUE] = true
	}
	return nil
}

// Match by registered original identity, not the currently selected target or
// version. If the CUE has changed, require explicit selection of every FILE.
// Existing historical receipts without this optional field behave as before.
func registeredCUERebindFiles(ctx context.Context, db metadataReader, archiveID int64, cue CUEBinding, digest string, count int) ([]int, error) {
	var original int64
	var raw string
	if err := db.QueryRowContext(ctx, `SELECT m.original_file_id,COALESCE(json_extract(c.receipt_json,'$.cue_rebind_requirements'),'[]') FROM archive_member m LEFT JOIN archive_creation c ON c.archive_id=m.archive_id WHERE m.archive_id=? AND m.id=? AND m.ended_at IS NULL`, archiveID, cue.MemberID).Scan(&original, &raw); err != nil {
		return nil, err
	}
	var requirements []CUERebindRequirement
	if err := json.Unmarshal([]byte(raw), &requirements); err != nil {
		return nil, err
	}
	for _, r := range requirements {
		if r.CUE.OriginalFileID != original {
			continue
		}
		if !validCUEDigest(r.CUESHA256) || !validRebindIndexes(r.Files, 99) {
			return nil, ErrReleaseConflict
		}
		if count <= 0 || count > 99 {
			return nil, ErrReleaseConflict
		}
		required := r.Files
		if r.CUE.VersionID != cue.VersionID || r.CUESHA256 != digest || !validRebindIndexes(required, count) {
			required = make([]int, count)
			for i := range required {
				required[i] = i
			}
		}
		if !validRebindIndexes(required, count) {
			return nil, ErrReleaseConflict
		}
		// Only a completed, real CUE confirmation of this exact member/version
		// may discharge the inherited requirement. A preview or target switch
		// never writes or clears it; ended links retain historical evidence.
		encoded, err := json.Marshal(required)
		if err != nil {
			return nil, err
		}
		var cleared bool
		err = db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM cue_confirmation cc JOIN archive_release_link l ON l.id=cc.archive_release_link_id WHERE l.archive_id=? AND cc.cue_version_id=? AND json_extract(cc.receipt_json,'$.preview.cue_sha256')=? AND json_extract(cc.receipt_json,'$.preview.request.cue.member_id')=? AND json_extract(cc.receipt_json,'$.preview.request.cue.location_id')=? AND json_extract(cc.receipt_json,'$.preview.request.rebound_files')=?)`, archiveID, cue.VersionID, digest, cue.MemberID, cue.LocationID, string(encoded)).Scan(&cleared)
		if err != nil {
			return nil, err
		}
		if cleared {
			return nil, nil
		}
		return required, nil
	}
	return nil, nil
}

func validateRegisteredCUERebind(ctx context.Context, db metadataReader, req CUEPreviewRequest, digest string) error {
	files, err := registeredCUERebindFiles(ctx, db, req.ArchiveID, req.CUE, digest, len(req.audioBindings()))
	if err != nil {
		return err
	}
	if !slices.Equal(files, req.ReboundFiles) {
		return fmt.Errorf("%w: 待核查 FILE 必须明确重新绑定", ErrReleaseConflict)
	}
	return nil
}
