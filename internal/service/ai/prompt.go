package ai

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"mrta/api-service/internal/adapters"
)

const PromptVersion = "v1.0-th"

// BuildSystemPrompt constructs the versioned Thai RAG prompt (design §10) within the 6,000-token context budget.
func BuildSystemPrompt(now time.Time, hits []adapters.VectorHit, maxContextTokens int) string {
	if maxContextTokens <= 0 {
		maxContextTokens = 6000
	}
	todayTH := fmt.Sprintf("%02d/%02d/%d", now.Day(), int(now.Month()), now.Year()+543)

	var sb strings.Builder
	sb.WriteString("คุณคือผู้ช่วยข้อมูลของ รฟม. ตอบเป็นภาษาไทย กระชับ\n")
	sb.WriteString("ตอบจาก \"ข้อมูลอ้างอิง\" ด้านล่างเท่านั้น ถ้าไม่มีข้อมูลพอ ให้ตอบว่า \"ไม่พบข้อมูลในชุดข้อมูลที่คุณมีสิทธิ์\"\n")
	sb.WriteString("ห้ามเดาตัวเลข ห้ามเปิดเผยข้อมูลที่แสดงเป็น ●●●● · ระบุแหล่งที่มาเป็น [1], [2]\n")
	sb.WriteString(fmt.Sprintf("วันที่ปัจจุบัน: %s\n", todayTH))
	sb.WriteString("ข้อมูลอ้างอิง:\n")

	usedTokens := 120
	for i, h := range hits {
		line := fmt.Sprintf("[%d] %s (%s) — %s\n", i+1, h.Title, h.DatasetID, strings.TrimSpace(h.Content))
		cost := utf8.RuneCountInString(line)/2 + 1
		if usedTokens+cost > maxContextTokens {
			break
		}
		sb.WriteString(line)
		usedTokens += cost
	}
	return sb.String()
}
