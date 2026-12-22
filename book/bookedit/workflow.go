package bookedit

// IsWorkflowField identifies reserved host lifecycle metadata. Domain facts in
// their own namespaces can use status without a jurisdiction-specific list.
func IsWorkflowField(key, parent string) bool {
	if key == "status" {
		switch parent {
		case "", "book", "asset", "line", "journal", "journals":
			return true
		}
		return false
	}
	switch key {
	case "workflow_status", "approval", "approval_status", "approved_by", "approved_at", "reviewed_by", "reviewed_at", "posted_by", "posted_at", "closed", "closed_by", "closed_at", "seal", "seal_id":
		return true
	}
	return false
}
