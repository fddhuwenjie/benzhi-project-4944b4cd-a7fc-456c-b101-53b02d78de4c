package evidence

import (
	"fmt"

	"polar-thaw/internal/workflow"
)

func VerifyChain(records []workflow.EvidenceRecord) error {
	previous := ""
	for index, record := range records {
		if record.PreviousDigest != previous {
			return fmt.Errorf("证据链第 %d 条 previous_digest 不连续", index+1)
		}
		if !VerifyRecord(record) {
			return fmt.Errorf("证据链第 %d 条摘要校验失败", index+1)
		}
		previous = record.RecordDigest
	}
	return nil
}

func LastDigest(records []workflow.EvidenceRecord) string {
	if len(records) == 0 {
		return ""
	}
	return records[len(records)-1].RecordDigest
}
