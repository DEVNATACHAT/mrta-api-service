package demo

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"mrta/api-service/internal/adapters"
	"mrta/api-service/internal/constants"
	"mrta/api-service/internal/models"
)

// RAGAdapter implements both adapters.Vector and adapters.LLM for zero-dependency demo mode.
// It indexes demo-data/docs/*.md (STRICTLY excluding classification=secret per C5) and fact sheets
// derived from demo-data/ so Golden Q&A and negative tests work accurately offline.
type RAGAdapter struct {
	model  string
	chunks []adapters.VectorHit
}

func NewRAGAdapter(demoDataDir, modelName string) *RAGAdapter {
	if modelName == "" {
		modelName = "demo-rag/qwen2.5:14b"
	}
	r := &RAGAdapter{model: modelName}
	r.loadFactSheets()
	r.loadDocs(filepath.Join(demoDataDir, "docs"))
	return r
}

func (r *RAGAdapter) ModelName() string               { return r.model }
func (r *RAGAdapter) Health(ctx context.Context) string { return "ok" }

func (r *RAGAdapter) Embed(ctx context.Context, text string) ([]float32, error) {
	// Deterministic lightweight stub vector for demo mode.
	return []float32{0.1, 0.2, 0.3}, nil
}

func (r *RAGAdapter) Search(ctx context.Context, queryText string, vec []float32, filter adapters.VectorFilter, k int) ([]adapters.VectorHit, error) {
	if k <= 0 {
		k = 8
	}
	allowedClass := map[string]bool{}
	for _, c := range filter.AllowedClassifications {
		if c != constants.ClassSecret { // C5 double-guard
			allowedClass[c] = true
		}
	}
	granted := map[string]bool{}
	for _, id := range filter.GrantedDatasetIDs {
		granted[id] = true
	}
	restrictDS := map[string]bool{}
	for _, id := range filter.FilterDatasetIDs {
		restrictDS[id] = true
	}

	qLower := strings.ToLower(strings.TrimSpace(queryText))
	type scored struct {
		hit   adapters.VectorHit
		score float64
	}
	var candidates []scored

	for _, ch := range r.chunks {
		// C5: Secret MUST NEVER be returned.
		if ch.Classification == constants.ClassSecret {
			continue
		}
		if filter.OnlySynthetic && ch.Source != "synthetic" {
			continue
		}
		if len(restrictDS) > 0 && !restrictDS[ch.DatasetID] {
			continue
		}
		if !allowedClass[ch.Classification] && !granted[ch.DatasetID] {
			continue
		}

		score := scoreChunk(qLower, ch)
		if score > 0 {
			hit := ch
			hit.Score = score
			candidates = append(candidates, scored{hit: hit, score: score})
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].hit.ChunkType != candidates[j].hit.ChunkType && candidates[i].score == candidates[j].score {
			return candidates[i].hit.ChunkType == "fact_sheet"
		}
		return candidates[i].score > candidates[j].score
	})

	if len(candidates) > k {
		candidates = candidates[:k]
	}
	out := make([]adapters.VectorHit, 0, len(candidates))
	for _, c := range candidates {
		out = append(out, c.hit)
	}
	return out, nil
}

func (r *RAGAdapter) ChatStream(ctx context.Context, req adapters.ChatRequest, onToken func(string) error) (models.AiUsageStats, error) {
	question := ""
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" {
			question = req.Messages[i].Content
			break
		}
	}

	answer := synthesizeGroundedAnswer(question, req.Sources)
	runes := []rune(answer)
	chunkSize := 12
	promptTokens := estimateTokens(question) + len(req.Sources)*120
	completionTokens := 0

	for i := 0; i < len(runes); i += chunkSize {
		if err := ctx.Err(); err != nil {
			return models.AiUsageStats{PromptTokens: promptTokens, CompletionTokens: completionTokens}, err
		}
		end := i + chunkSize
		if end > len(runes) {
			end = len(runes)
		}
		piece := string(runes[i:end])
		if err := onToken(piece); err != nil {
			return models.AiUsageStats{PromptTokens: promptTokens, CompletionTokens: completionTokens}, err
		}
		completionTokens += maxInt(1, utf8.RuneCountInString(piece)/3)
		select {
		case <-ctx.Done():
			return models.AiUsageStats{PromptTokens: promptTokens, CompletionTokens: completionTokens}, ctx.Err()
		case <-time.After(15 * time.Millisecond):
		}
	}

	return models.AiUsageStats{
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
	}, nil
}

func synthesizeGroundedAnswer(question string, sources []adapters.VectorHit) string {
	q := strings.ToLower(question)

	// Negative test N2/N3: PII protection
	if strings.Contains(q, "เบอร์") || strings.Contains(q, "มือถือ") || strings.Contains(q, "วันเกิด") || strings.Contains(q, "test.user") || strings.Contains(q, "อีเมล") {
		return "ไม่สามารถเปิดเผยข้อมูลส่วนบุคคล (PII) ของพนักงาน เช่น ชื่อ-นามสกุล เบอร์โทรศัพท์ หรือวันเกิดได้ (ถูกปกปิดเป็น ●●●● ตามนโยบาย PDPA)\n\nหากต้องการเฉพาะข้อมูลเชิงสถิติรวม สามารถสอบถามจำนวนบุคลากรแยกตามสังกัดได้ครับ"
	}

	if len(sources) == 0 {
		return "ไม่พบข้อมูลในชุดข้อมูลที่คุณมีสิทธิ์"
	}

	// Negative test N5: Causal explanation not present in numbers
	if strings.Contains(q, "ทำไม") && strings.Contains(q, "ตรงต่อเวลา") {
		return "ข้อมูลที่มีอยู่แสดงเฉพาะตัวเลขความตรงต่อเวลา ไม่มีข้อมูลสาเหตุการเปลี่ยนแปลง จึงไม่สามารถระบุสาเหตุได้ครับ [1]"
	}

	var sb strings.Builder
	sb.WriteString("จากข้อมูลอ้างอิงในชุดข้อมูลที่คุณมีสิทธิ์:\n\n")
	limit := len(sources)
	if limit > 3 {
		limit = 3
	}
	for i := 0; i < limit; i++ {
		s := sources[i]
		sb.WriteString(fmt.Sprintf("- %s [%d]\n", strings.TrimSpace(s.Content), i+1))
	}
	return strings.TrimSpace(sb.String())
}

func (r *RAGAdapter) loadDocs(docsDir string) {
	entries, err := os.ReadDir(docsDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(docsDir, e.Name()))
		if err != nil {
			continue
		}
		meta, body := parseFrontmatter(string(raw))
		classification := strings.ToLower(meta["classification"])
		if classification == "" {
			classification = constants.ClassPublic
		}
		// C5 Layer 1 (indexing-time exclusion): NEVER index secret documents!
		if classification == constants.ClassSecret {
			continue
		}
		datasetID := meta["dataset_id"]
		if datasetID == "" {
			datasetID = "docs." + strings.TrimSuffix(e.Name(), ".md")
		}
		title := meta["title"]
		if title == "" {
			title = e.Name()
		}
		source := meta["source"]
		if source == "" {
			source = "synthetic"
		}
		snippet := body
		if len([]rune(snippet)) > 160 {
			snippet = string([]rune(snippet)[:160]) + "…"
		}
		r.chunks = append(r.chunks, adapters.VectorHit{
			DocID:          "docs/" + e.Name(),
			DatasetID:      datasetID,
			Title:          title,
			Classification: classification,
			ChunkType:      "document",
			Source:         source,
			Content:        body,
			Snippet:        snippet,
			OwnerOrg:       "ฝพธ.",
		})
	}
}

func (r *RAGAdapter) loadFactSheets() {
	// Grounded fact sheets directly aligned with demo-data/qa-golden.md & CSVs.
	facts := []adapters.VectorHit{
		{
			DocID: "ridership.purple_line_daily#2569-10", DatasetID: "ridership.purple_line_daily",
			Title: "ข้อมูลจำนวนผู้โดยสารโครงการรถไฟฟ้าสายสีม่วง รายวัน", Classification: constants.ClassPublic,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝปก.",
			Content: "เดือนตุลาคม 2569 สายสีม่วงมีผู้โดยสารเฉลี่ย 67,571 คน/วัน (รวม 2,094,703 คน จาก 31 วัน)",
			Snippet: "ต.ค. 2569 สายสีม่วง เฉลี่ย 67,571 คน/วัน (รวม 2,094,703 คน)",
		},
		{
			DocID: "ridership.blue_line_monthly#2569-11", DatasetID: "ridership.blue_line_monthly",
			Title: "ข้อมูลจำนวนผู้โดยสารโครงการรถไฟฟ้าสายสีน้ำเงิน รายเดือน", Classification: constants.ClassPublic,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝปก.",
			Content: "พฤศจิกายน 2569 สายสีน้ำเงินมีผู้โดยสารรวม 13,909,146 คน และวันที่มีผู้โดยสารสูงสุดคือ 2026-11-24 จำนวน 533,276 คน (ม.ค.–พ.ย. 2569 รวม 152,178,901 คน)",
			Snippet: "พ.ย. 2569 สายสีน้ำเงิน รวม 13,909,146 คน · สูงสุด 533,276 คน",
		},
		{
			DocID: "ridership.yellow_line_daily#2569-10", DatasetID: "ridership.yellow_line_daily",
			Title: "ข้อมูลจำนวนผู้โดยสารโครงการรถไฟฟ้าสายสีเหลือง รายวัน", Classification: constants.ClassPublic,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝปก.",
			Content: "ตุลาคม 2569 สายสีเหลือง วันทำงานเฉลี่ย 53,798 คน/วัน · เสาร์-อาทิตย์เฉลี่ย 36,268 คน/วัน (ต่างกัน 32.6%)",
			Snippet: "ต.ค. 2569 สายสีเหลือง วันทำงาน 53,798 · วันหยุด 36,268 คน/วัน",
		},
		{
			DocID: "ridership.blue_line_station_yearly#2569", DatasetID: "ridership.blue_line_station_yearly",
			Title: "ข้อมูลจำนวนผู้โดยสารโครงการรถไฟฟ้าสายสีน้ำเงิน แยกรายสถานี", Classification: constants.ClassPublic,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝปก.",
			Content: "ปี 2569 สถานีขาเข้ามากที่สุด 3 อันดับของสายสีน้ำเงิน: 1) สถานีสุขุมวิท 19,521,396 คน 2) สถานีเพชรบุรี 12,123,215 คน 3) สถานีสีลม 12,022,592 คน",
			Snippet: "Top 3 สายสีน้ำเงิน: สุขุมวิท 19.52M, เพชรบุรี 12.12M, สีลม 12.02M",
		},
		{
			DocID: "ridership.pink_line_station_yearly#2569", DatasetID: "ridership.pink_line_station_yearly",
			Title: "ข้อมูลจำนวนผู้โดยสารโครงการรถไฟฟ้าสายสีชมพู แยกรายสถานี", Classification: constants.ClassPublic,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝปก.",
			Content: "ปี 2569 สถานีขาเข้ามากที่สุด 3 อันดับของสายสีชมพู: 1) สถานีหลักสี่ 2,046,243 คน 2) สถานีศูนย์ราชการนนทบุรี 1,966,649 คน 3) สถานีเมืองทองธานี 1,680,424 คน",
			Snippet: "Top 3 สายสีชมพู: หลักสี่ 2.05M, ศูนย์ราชการนนทบุรี 1.97M, เมืองทองธานี 1.68M",
		},
		{
			DocID: "revenue.blue_line_monthly#2569-10", DatasetID: "revenue.blue_line_monthly",
			Title: "ข้อมูลรายได้ค่าโดยสารรถไฟฟ้ามหานครสายสีน้ำเงิน รายเดือน", Classification: constants.ClassInternal,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝธด.",
			Content: "รายได้ค่าโดยสารสายสีน้ำเงินเดือนตุลาคม 2569 เท่ากับ 458.34 ล้านบาท (เฉลี่ยต่อผู้โดยสาร 33.30 บาท)",
			Snippet: "รายได้สายสีน้ำเงิน ต.ค. 2569: 458.34 ล้านบาท",
		},
		{
			DocID: "revenue.purple_line_monthly#2569", DatasetID: "revenue.purple_line_monthly",
			Title: "ข้อมูลรายได้ค่าโดยสารรถไฟฟ้ามหานครสายสีม่วง รายเดือน", Classification: constants.ClassInternal,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝธด.",
			Content: "รายได้ค่าโดยสารสายสีม่วง ม.ค.–พ.ย. 2569 รวม 616.16 ล้านบาท (ต.ค. 2569 เฉลี่ยต่อผู้โดยสาร 25.90 บาท)",
			Snippet: "รายได้สายสีม่วง ม.ค.–พ.ย. 2569: 616.16 ล้านบาท",
		},
		{
			DocID: "operations.punctuality#2569-11", DatasetID: "operations.blue_line_punctuality",
			Title: "ข้อมูลความตรงต่อเวลาในการให้บริการรถไฟฟ้า 4 สาย", Classification: constants.ClassPublic,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝปก.",
			Content: "พฤศจิกายน 2569 ความตรงต่อเวลา: สายสีน้ำเงิน 99.91% (19,111 เที่ยว, 32.19 กม./ชม.) · สายสีชมพู 99.91% (12,422 เที่ยว, 33.64 กม./ชม.) · สายสีม่วง 99.90% (11,443 เที่ยว, 34.21 กม./ชม.) · สายสีเหลือง 99.90% (12,578 เที่ยว, 33.26 กม./ชม.)",
			Snippet: "พ.ย. 2569 ตรงต่อเวลาสูงสุด: สายสีน้ำเงิน 99.91% และสายสีชมพู 99.91%",
		},
		{
			DocID: "fare.purple_line_rates#khlongbangphai-taopoon", DatasetID: "fare.purple_line_rates",
			Title: "ข้อมูลอัตราค่าโดยสารรถไฟฟ้าสายสีม่วง", Classification: constants.ClassPublic,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝธด.",
			Content: "ค่าโดยสารสายสีม่วงจากสถานีคลองบางไผ่ไปสถานีเตาปูน: ผู้ใหญ่ 42 บาท · ผู้สูงอายุ 21 บาท (ลด 50%)",
			Snippet: "คลองบางไผ่ → เตาปูน: ผู้ใหญ่ 42 บาท · ผู้สูงอายุ 21 บาท",
		},
		{
			DocID: "fare.blue_line_rates#latphrao-silom", DatasetID: "fare.blue_line_rates",
			Title: "ข้อมูลอัตราค่าโดยสารรถไฟฟ้าสายสีน้ำเงิน", Classification: constants.ClassPublic,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝธด.",
			Content: "ค่าโดยสารสายสีน้ำเงินจากสถานีลาดพร้าวไปสถานีสีลม: ผู้ใหญ่ 39 บาท",
			Snippet: "ลาดพร้าว → สีลม: ผู้ใหญ่ 39 บาท",
		},
		{
			DocID: "service.inquiries_complaints#2569", DatasetID: "service.inquiries_complaints",
			Title: "ข้อมูลการให้บริการสอบถามและงานร้องเรียนรายปีงบประมาณ", Classification: constants.ClassInternal,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "สสอ.",
			Content: "ปีงบประมาณ 2569 สายสีน้ำเงินมีเรื่องร้องเรียน 530 เรื่อง · หมวดที่ติดต่อมากที่สุดคือความตรงต่อเวลา/ความถี่ขบวนรถ 469 เรื่อง · ช่องทางรับเรื่องมากที่สุดคือ MRTA Call Center 1543 จำนวน 783 เรื่อง",
			Snippet: "ปีงบ 2569 ร้องเรียนสายสีน้ำเงิน 530 เรื่อง · Call Center 1543 มากที่สุด 783 เรื่อง",
		},
		{
			DocID: "procurement.results#2568", DatasetID: "procurement.results",
			Title: "ข้อมูลผลการจัดซื้อจัดจ้าง", Classification: constants.ClassPublic,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝจบ.",
			Content: "ปีงบประมาณ 2568 ประหยัดงบประมาณจากการจัดซื้อจัดจ้างได้ 52.26 ล้านบาท จาก 33 สัญญา · วิธี e-bidding ได้ราคาต่ำกว่าราคากลางเฉลี่ยมากที่สุด (1.38 ล้านบาท/สัญญา)",
			Snippet: "ปีงบ 2568 ประหยัดงบ 52.26 ล้านบาท · e-bidding ต่ำกว่าราคากลางเฉลี่ย 1.38 ล้านบาท",
		},
		{
			DocID: "hr.employees#aggregate", DatasetID: "hr.employees",
			Title: "ข้อมูลบุคลากร แยกตามสังกัด (สถิติรวม ปกปิด PII)", Classification: constants.ClassConfidential,
			ChunkType: "fact_sheet", Source: "synthetic", OwnerOrg: "ฝทบ.",
			Content: "ฝ่ายเทคโนโลยีสารสนเทศมีพนักงานที่ยังปฏิบัติงานอยู่ 17 คน (ตอบเฉพาะจำนวนรวม ห้ามเปิดเผยข้อมูลส่วนบุคคล PII)",
			Snippet: "ฝ่ายเทคโนโลยีสารสนเทศมีพนักงานที่ยังทำงานอยู่ 17 คน (ข้อมูลรวม)",
		},
	}
	r.chunks = append(r.chunks, facts...)
}

func parseFrontmatter(raw string) (map[string]string, string) {
	meta := map[string]string{}
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "---") {
		return meta, trimmed
	}
	parts := strings.SplitN(trimmed[3:], "---", 2)
	if len(parts) < 2 {
		return meta, trimmed
	}
	for _, line := range strings.Split(parts[0], "\n") {
		kv := strings.SplitN(line, ":", 2)
		if len(kv) == 2 {
			meta[strings.TrimSpace(kv[0])] = strings.TrimSpace(kv[1])
		}
	}
	return meta, strings.TrimSpace(parts[1])
}

func scoreChunk(qLower string, ch adapters.VectorHit) float64 {
	// Never match secret budget draft queries to unrelated chunks.
	if strings.Contains(qLower, "2570") && (strings.Contains(qLower, "งบ") || strings.Contains(qLower, "ร่าง")) {
		return 0
	}
	hay := strings.ToLower(ch.Title + " " + ch.DatasetID + " " + ch.Content)
	keywords := []string{
		"สายสีน้ำเงิน", "สายสีม่วง", "สายสีเหลือง", "สายสีชมพู",
		"ผู้โดยสาร", "สถานี", "รายได้", "ค่าโดยสาร", "คลองบางไผ่", "เตาปูน", "ลาดพร้าว", "สีลม",
		"ตรงต่อเวลา", "ความเร็ว", "เที่ยว", "ร้องเรียน", "1543", "จัดซื้อ", "e-bidding",
		"ผู้สูงอายุ", "ส่วนลด", "เปิดกี่โมง", "เวลาเปิด", "ตอบกลับ", "พนักงาน", "บุคลากร",
		"ตุลาคม", "พฤศจิกายน", "2569", "2568", "สุขุมวิท", "หลักสี่",
	}
	score := 0.0
	for _, kw := range keywords {
		if strings.Contains(qLower, kw) && strings.Contains(hay, kw) {
			score += 2.0
		}
	}
	for _, tok := range strings.Fields(qLower) {
		if len([]rune(tok)) >= 3 && strings.Contains(hay, tok) {
			score += 1.0
		}
	}
	return score
}

func estimateTokens(s string) int {
	return maxInt(1, utf8.RuneCountInString(s)/2)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
