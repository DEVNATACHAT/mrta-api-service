package voice

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"mrta/api-service/internal/models"
	"mrta/api-service/internal/repositories"
	"mrta/api-service/internal/responsex"
)

var periodScales = map[string]float64{
	"7d":     0.26,
	"30d":    1.0,
	"90d":    2.85,
	"fy2569": 8.4,
}

var lineScales = map[string]float64{
	"all":          1.0,
	"":             1.0,
	"ทั้งหมด":      1.0,
	"สายสีน้ำเงิน": 0.48,
	"blue":         0.48,
	"สายสีม่วง":    0.21,
	"purple":       0.21,
	"สายสีเหลือง":  0.16,
	"yellow":       0.16,
	"สายสีชมพู":    0.15,
	"pink":         0.15,
}

var lineCanonical = map[string]string{
	"all":          "all",
	"":             "all",
	"ทั้งหมด":      "all",
	"สายสีน้ำเงิน": "สายสีน้ำเงิน",
	"blue":         "สายสีน้ำเงิน",
	"สายสีม่วง":    "สายสีม่วง",
	"purple":       "สายสีม่วง",
	"สายสีเหลือง":  "สายสีเหลือง",
	"yellow":       "สายสีเหลือง",
	"สายสีชมพู":    "สายสีชมพู",
	"pink":         "สายสีชมพู",
}

type Service struct {
	mu     sync.RWMutex
	store  repositories.Store
	topics []models.VoiceTopic
}

func NewService(store repositories.Store) *Service {
	s := &Service{store: store}
	s.topics = seedTopics()
	return s
}

func normalizeFilters(period, line, topic string) (string, string, string, float64, float64, error) {
	p := strings.TrimSpace(period)
	if p == "" {
		p = "30d"
	}
	pScale, ok := periodScales[p]
	if !ok {
		return "", "", "", 0, 0, responsex.Validation("period ไม่ถูกต้อง", "Invalid period filter", models.FieldError{
			Field: "period", Code: "invalid_enum", Message: "period ต้องเป็น 7d, 30d, 90d หรือ fy2569",
		})
	}

	lRaw := strings.TrimSpace(line)
	lKey := strings.ToLower(lRaw)
	if _, exists := lineScales[lRaw]; exists {
		lKey = lRaw
	}
	lScale, ok := lineScales[lKey]
	if !ok {
		return "", "", "", 0, 0, responsex.Validation("line ไม่ถูกต้อง", "Invalid line filter", models.FieldError{
			Field: "line", Code: "invalid_enum", Message: "line ต้องเป็น all, สายสีน้ำเงิน, สายสีม่วง, สายสีเหลือง หรือ สายสีชมพู",
		})
	}
	lCanon := lineCanonical[lKey]

	t := strings.TrimSpace(topic)
	if t == "" {
		t = "all"
	}
	return p, lCanon, t, pScale, lScale, nil
}

func scaleTopic(t models.VoiceTopic, multiplier float64, line string) models.VoiceTopic {
	cp := t
	if line != "all" {
		filtered := make([]models.VoicePostSample, 0, len(t.Posts))
		for _, post := range t.Posts {
			if post.Line == line || post.Line == "ทุกสาย" {
				filtered = append(filtered, post)
			}
		}
		if len(filtered) > 0 {
			cp.Posts = filtered
		}
	}
	if multiplier == 1.0 {
		return cp
	}
	postCount := int(math.Max(12, math.Round(float64(t.PostCount)*multiplier)))
	posCount := int(math.Round(float64(postCount*t.PositivePct) / 100.0))
	negCount := int(math.Round(float64(postCount*t.NegativePct) / 100.0))
	neuCount := postCount - posCount - negCount
	if neuCount < 0 {
		neuCount = 0
	}
	cp.PostCount = postCount
	cp.PositiveCount = posCount
	cp.NeutralCount = neuCount
	cp.NegativeCount = negCount
	return cp
}

func (s *Service) ListTopics(ctx context.Context, period, line, topic string) ([]models.VoiceTopic, string, string, string, error) {
	p, l, tFilter, pScale, lScale, err := normalizeFilters(period, line, topic)
	if err != nil {
		return nil, "", "", "", err
	}
	mult := pScale * lScale

	s.mu.RLock()
	defer s.mu.RUnlock()

	var out []models.VoiceTopic
	for _, item := range s.topics {
		if tFilter != "all" && item.ID != tFilter && item.Name != tFilter {
			continue
		}
		out = append(out, scaleTopic(item, mult, l))
	}
	return out, p, l, tFilter, nil
}

func (s *Service) GetSummary(ctx context.Context, period, line, topic string) (*models.VoiceSummary, error) {
	topics, p, l, tFilter, err := s.ListTopics(ctx, period, line, topic)
	if err != nil {
		return nil, err
	}

	// Default baseline matches MRTA wireframe exactly (30d + all + all).
	if p == "30d" && l == "all" && tFilter == "all" {
		return &models.VoiceSummary{
			Period:        p,
			Line:          l,
			Topic:         tFilter,
			TotalPosts:    1240,
			PositivePct:   42,
			NeutralPct:    31,
			NegativePct:   27,
			PositiveCount: 521,
			NeutralCount:  384,
			NegativeCount: 335,
		}, nil
	}

	if tFilter == "all" {
		m := periodScales[p] * lineScales[l]
		total := int(math.Max(40, math.Round(1240.0*m)))
		return &models.VoiceSummary{
			Period:        p,
			Line:          l,
			Topic:         tFilter,
			TotalPosts:    total,
			PositivePct:   42,
			NeutralPct:    31,
			NegativePct:   27,
			PositiveCount: int(math.Round(float64(total*42) / 100.0)),
			NeutralCount:  int(math.Round(float64(total*31) / 100.0)),
			NegativeCount: int(math.Round(float64(total*27) / 100.0)),
		}, nil
	}

	if len(topics) == 0 {
		return nil, responsex.NotFound("ไม่พบประเด็นที่ระบุ", "Voice topic not found")
	}
	single := topics[0]
	return &models.VoiceSummary{
		Period:        p,
		Line:          l,
		Topic:         tFilter,
		TotalPosts:    single.PostCount,
		PositivePct:   single.PositivePct,
		NeutralPct:    single.NeutralPct,
		NegativePct:   single.NegativePct,
		PositiveCount: single.PositiveCount,
		NeutralCount:  single.NeutralCount,
		NegativeCount: single.NegativeCount,
	}, nil
}

func (s *Service) PatchTopic(ctx context.Context, actor models.Principal, topicID string, in models.VoiceTopicPatch, ip, reqID string) (*models.VoiceTopic, error) {
	catGroup := strings.TrimSpace(in.CategoryGroup)
	if catGroup == "" {
		catGroup = strings.TrimSpace(in.CategoryGroupSN)
	}
	confNote := strings.TrimSpace(in.ConfidenceNote)
	if confNote == "" {
		confNote = strings.TrimSpace(in.ConfidenceNotSN)
	}
	conf := strings.TrimSpace(in.Confidence)
	name := strings.TrimSpace(in.Name)

	if catGroup == "" && conf == "" && confNote == "" && name == "" {
		return nil, responsex.Validation(
			"กรุณาระบุข้อมูลอย่างน้อย 1 ฟิลด์เพื่อปรับปรุงประเด็น",
			"At least one updatable field is required",
			models.FieldError{Field: "categoryGroup", Code: "required", Message: "กรุณาระบุ categoryGroup, confidence หรือ confidenceNote"},
		)
	}
	if conf != "" && conf != "สูง" && conf != "ปานกลาง" && conf != "ควรตรวจทาน" {
		return nil, responsex.Validation("ระดับความมั่นใจไม่ถูกต้อง", "Invalid confidence level", models.FieldError{
			Field: "confidence", Code: "invalid_enum", Message: "confidence ต้องเป็น สูง, ปานกลาง หรือ ควรตรวจทาน",
		})
	}

	s.mu.Lock()
	idx := -1
	for i := range s.topics {
		if s.topics[i].ID == topicID {
			idx = i
			break
		}
	}
	if idx == -1 {
		s.mu.Unlock()
		return nil, responsex.NotFound("ไม่พบประเด็นที่ระบุ", "Voice topic not found")
	}

	before := map[string]any{
		"categoryGroup":  s.topics[idx].CategoryGroup,
		"confidence":     s.topics[idx].Confidence,
		"confidenceNote": s.topics[idx].ConfidenceNote,
	}

	if name != "" {
		s.topics[idx].Name = name
	}
	if catGroup != "" {
		s.topics[idx].CategoryGroup = catGroup
		if conf == "" {
			s.topics[idx].Confidence = "สูง"
		}
		if confNote == "" {
			reviewer := actor.DisplayName
			if reviewer == "" {
				reviewer = actor.Username
			}
			s.topics[idx].ConfidenceNote = fmt.Sprintf("ผ่านการตรวจทานและยืนยันหมวดหมู่โดย %s", reviewer)
		}
	}
	if conf != "" {
		s.topics[idx].Confidence = conf
	}
	if confNote != "" {
		s.topics[idx].ConfidenceNote = confNote
	}
	s.topics[idx].UpdatedAt = time.Now().UTC()
	s.topics[idx].UpdatedBy = actor.Username

	updated := s.topics[idx]
	s.mu.Unlock()

	if s.store != nil {
		id := topicID
		_ = s.store.CreateAuditLog(ctx, models.AuditLog{
			OccurredAt:   updated.UpdatedAt,
			Actor:        models.AuditActor{ID: actor.Sub, Username: actor.Username},
			Action:       "voice.topic.update",
			ResourceType: "dataset",
			ResourceID:   &id,
			Result:       "success",
			IP:           ip,
			RequestID:    reqID,
			Details: map[string]any{
				"before": before,
				"after": map[string]any{
					"categoryGroup":  updated.CategoryGroup,
					"confidence":     updated.Confidence,
					"confidenceNote": updated.ConfidenceNote,
				},
				"note": in.Note,
			},
		})
	}

	return &updated, nil
}

func seedTopics() []models.VoiceTopic {
	ts := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	return []models.VoiceTopic{
		{
			ID:                   "fare",
			Name:                 "ค่าโดยสาร",
			CategoryGroup:        "ราคาและโปรโมชัน",
			PostCount:            320,
			PositivePct:          20,
			NeutralPct:           25,
			NegativePct:          55,
			PositiveCount:        64,
			NeutralCount:         80,
			NegativeCount:        176,
			NetSentiment:         -35,
			SampleQuote:          "ค่าเดินทางแต่ละวันค่อนข้างสูง อยากให้มีโปรรายเดือน หรือแพ็กเกจเหมาเที่ยวสำหรับคนทำงานที่ต้องต่อสายทุกวัน",
			Summary:              "ผู้โพสต์ส่วนใหญ่พูดถึงภาระค่าเดินทางประจำวันเมื่อมีการเชื่อมต่อข้ามสาย และเสนอให้พิจารณาแพ็กเกจบัตรโดยสารรายเดือนหรือโปรโมชันลดค่าแรกเข้าซ้ำซ้อน รวมถึงชื่นชมสิทธิส่วนลดผู้สูงอายุ 50%",
			DetectedKeywords:     []string{"แพง", "ค่าเดินทางสูง", "โปรรายเดือน", "ค่าแรกเข้า", "เหมาเที่ยว", "ส่วนลดผู้สูงอายุ"},
			ClassificationReason: "ระบบตรวจพบกลุ่มคำเกี่ยวกับอัตราค่าโดยสารและข้อเสนอโปรโมชัน เช่น “แพง”, “ค่าเดินทางสูง”, “โปรรายเดือน”, “บัตรโดยสาร” ในข้อความสาธารณะ",
			Confidence:           "สูง",
			ConfidenceNote:       "คำสำคัญชัดเจนและตรงหมวดหมู่ 93% จากการตรวจสอบตัวอย่าง",
			UpdatedAt:            ts,
			Posts: []models.VoicePostSample{
				{ID: "p-fare-1", Text: "ค่าเดินทางแต่ละวันค่อนข้างสูง อยากให้มีโปรรายเดือน หรือแพ็กเกจเหมาเที่ยวสำหรับคนทำงานที่ต้องนั่งไปกลับทุกวัน", Date: "14 ธ.ค. 2569", Platform: "X (Twitter)", Line: "สายสีน้ำเงิน", Sentiment: "negative", MatchedKeywords: []string{"ค่าเดินทางสูง", "โปรรายเดือน"}},
				{ID: "p-fare-2", Text: "ต่อสายจากสีม่วงเข้าสีน้ำเงินถ้ามีระบบยกเว้นค่าแรกเข้าถาวรจะช่วยลดภาระค่าใช้จ่ายได้เยอะมากเลยครับ", Date: "13 ธ.ค. 2569", Platform: "Facebook", Line: "สายสีม่วง", Sentiment: "negative", MatchedKeywords: []string{"ค่าแรกเข้า", "ลดภาระ"}},
				{ID: "p-fare-3", Text: "สอบถามครับ บัตร EMV แตะจ่ายสายสีชมพูกับสายสีน้ำเงินคิดค่าโดยสารรวมกันหรือแยกกันครับ", Date: "12 ธ.ค. 2569", Platform: "Pantip", Line: "สายสีชมพู", Sentiment: "neutral", MatchedKeywords: []string{"ค่าโดยสาร", "บัตร EMV"}},
				{ID: "p-fare-4", Text: "พาคุณแม่ไปหาหมอใช้บัตรผู้สูงอายุลด 50% สะดวกและคุ้มมากครับ เจ้าหน้าที่ช่วยออกบัตรเร็วด้วย", Date: "11 ธ.ค. 2569", Platform: "Facebook", Line: "สายสีน้ำเงิน", Sentiment: "positive", MatchedKeywords: []string{"ส่วนลดผู้สูงอายุ", "คุ้มมาก"}},
				{ID: "p-fare-5", Text: "สายสีเหลืองนั่งสั้น ๆ 3 สถานีราคาค่อนข้างแรงถ้าเทียบกับรถเมล์ แต่ยอมจ่ายเพราะไม่ต้องติดถนนลาดพร้าว", Date: "10 ธ.ค. 2569", Platform: "TikTok", Line: "สายสีเหลือง", Sentiment: "negative", MatchedKeywords: []string{"ราคาค่อนข้างแรง", "แพง"}},
			},
		},
		{
			ID:                   "frequency",
			Name:                 "ความถี่และความตรงเวลา",
			CategoryGroup:        "การเดินรถและปฏิบัติการ",
			PostCount:            285,
			PositivePct:          30,
			NeutralPct:           40,
			NegativePct:          30,
			PositiveCount:        86,
			NeutralCount:         114,
			NegativeCount:        85,
			NetSentiment:         0,
			SampleQuote:          "ช่วงเย็นรอรถนานกว่าปกติ วันนี้มีเหตุขัดข้องไหม อยากให้แจ้งเวลาขบวนถัดไปบนแอปให้ตรงกับหน้าชานชาลา",
			Summary:              "ความคิดเห็นอยู่ในระดับสมดุล (อารมณ์สุทธิ 0) โดยเสียงเชิงบวกชื่นชมความตรงเวลาในชั่วโมงปกติและช่วงเช้า ขณะที่เสียงเชิงลบกระจุกตัวในช่วงเย็นวันศุกร์หรือวันฝนตกที่ผู้โดยสารหนาแน่นและต้องการการแจ้งเตือนสถานะเดินรถที่รวดเร็วขึ้น",
			DetectedKeywords:     []string{"รอนาน", "ตรงเวลา", "ขบวนถัดไป", "เหตุขัดข้อง", "ชั่วโมงเร่งด่วน", "ความถี่"},
			ClassificationReason: "ระบบตรวจพบคำเกี่ยวกับระยะเวลารอคอย ตารางเดินรถ และความถี่ขบวน เช่น “รอนาน”, “เหตุขัดข้อง”, “ตรงเวลา”, “ช่วงเย็น”",
			Confidence:           "ปานกลาง",
			ConfidenceNote:       "บางโพสต์เป็นการสอบถามสถานะเดินรถแบบไม่ระบุอารมณ์ชัดเจน (40% เป็นกลาง)",
			UpdatedAt:            ts,
			Posts: []models.VoicePostSample{
				{ID: "p-freq-1", Text: "ช่วงเย็นรอรถนานกว่าปกติ วันนี้มีเหตุขัดข้องไหมครับ ที่สถานีเพชรบุรีคนค่อนข้างแน่น", Date: "14 ธ.ค. 2569", Platform: "X (Twitter)", Line: "สายสีน้ำเงิน", Sentiment: "negative", MatchedKeywords: []string{"รอนาน", "เหตุขัดข้อง"}},
				{ID: "p-freq-2", Text: "เช้านี้สายสีน้ำเงินมาถี่มาก รอไม่ถึง 3 นาทีก็ได้ขึ้นแล้ว กะเวลาเข้าประชุมได้เป๊ะเลย", Date: "13 ธ.ค. 2569", Platform: "X (Twitter)", Line: "สายสีน้ำเงิน", Sentiment: "positive", MatchedKeywords: []string{"มาถี่มาก", "ตรงเวลา"}},
				{ID: "p-freq-3", Text: "สายสีเหลืองวันเสาร์-อาทิตย์ปล่อยขบวนรถทุกกี่นาทีครับ จะได้เผื่อเวลาไปต่อรถ", Date: "12 ธ.ค. 2569", Platform: "Facebook", Line: "สายสีเหลือง", Sentiment: "neutral", MatchedKeywords: []string{"ความถี่", "ขบวนรถ"}},
				{ID: "p-freq-4", Text: "สายสีม่วงหลัง 20:00 น. ช่วงห่างขบวนค่อนข้างนาน อยากให้เพิ่มความถี่อีกนิดช่วงวันธรรมดา", Date: "9 ธ.ค. 2569", Platform: "Pantip", Line: "สายสีม่วง", Sentiment: "negative", MatchedKeywords: []string{"รอนาน", "เพิ่มความถี่"}},
			},
		},
		{
			ID:                   "cleanliness",
			Name:                 "ความสะอาดและความปลอดภัย",
			CategoryGroup:        "คุณภาพสถานีและบริการ",
			PostCount:            190,
			PositivePct:          65,
			NeutralPct:           20,
			NegativePct:          15,
			PositiveCount:        124,
			NeutralCount:         38,
			NegativeCount:        28,
			NetSentiment:         50,
			SampleQuote:          "สถานีสะอาด เจ้าหน้าที่ช่วยแนะนำทางได้ดี แอร์ในขบวนเย็นสบาย มี รปภ. ดูแลประจำจุดตรวจตลอด",
			Summary:              "เป็นประเด็นที่มีเสียงตอบรับเชิงบวกสูงสุด (+50) ผู้โดยสารชื่นชมความสะอาดภายในสถานีและขบวนรถ รวมถึงความสุภาพและการช่วยเหลือของเจ้าหน้าที่และ รปภ. มีข้อเสนอเล็กน้อยเรื่องแสงสว่างทางเดินเชื่อมบางจุดในเวลากลางคืน",
			DetectedKeywords:     []string{"สะอาด", "ปลอดภัย", "เจ้าหน้าที่", "แนะนำทาง", "รปภ.", "แสงสว่าง"},
			ClassificationReason: "ระบบตรวจพบคำชื่นชมและข้อสังเกตด้านสุขอนามัยและความปลอดภัย เช่น “สะอาด”, “เจ้าหน้าที่ช่วยแนะนำทาง”, “ปลอดภัย”, “รปภ.”",
			Confidence:           "สูง",
			ConfidenceNote:       "รูปประโยคแสดงความพึงพอใจชัดเจน ความแม่นยำในการจัดกลุ่มสูง",
			UpdatedAt:            ts,
			Posts: []models.VoicePostSample{
				{ID: "p-clean-1", Text: "สถานีสะอาด เจ้าหน้าที่ช่วยแนะนำทางได้ดีมากครับ โดยเฉพาะสถานีศูนย์วัฒนธรรมฯ ช่วงจัดงาน", Date: "14 ธ.ค. 2569", Platform: "Facebook", Line: "สายสีน้ำเงิน", Sentiment: "positive", MatchedKeywords: []string{"สะอาด", "เจ้าหน้าที่ช่วยแนะนำทาง"}},
				{ID: "p-clean-2", Text: "ขึ้นสายสีชมพูครั้งแรก ประทับใจความใหม่และความสะอาดของชานชาลา มีประตูกั้นทุกสถานีรู้สึกปลอดภัยดีค่ะ", Date: "13 ธ.ค. 2569", Platform: "TikTok", Line: "สายสีชมพู", Sentiment: "positive", MatchedKeywords: []string{"สะอาด", "ปลอดภัย"}},
				{ID: "p-clean-3", Text: "ทางออก 2 ช่วงค่ำไฟส่องสว่างบางดวงดับ อยากให้เจ้าหน้าที่ช่วยตรวจสอบเพื่อความปลอดภัยคนเดินกลับบ้านครับ", Date: "11 ธ.ค. 2569", Platform: "X (Twitter)", Line: "สายสีม่วง", Sentiment: "negative", MatchedKeywords: []string{"แสงสว่าง", "ปลอดภัย"}},
				{ID: "p-clean-4", Text: "สอบถามว่าในสถานีมีจุดบริการห้องน้ำหรือตู้น้ำดื่มตรงบริเวณไหนบ้างครับ", Date: "10 ธ.ค. 2569", Platform: "Pantip", Line: "ทุกสาย", Sentiment: "neutral", MatchedKeywords: []string{"สถานี", "สิ่งอำนวยความสะดวก"}},
			},
		},
		{
			ID:                   "parking",
			Name:                 "ที่จอดรถ",
			CategoryGroup:        "อาคารจอดแล้วจร (Park & Ride)",
			PostCount:            145,
			PositivePct:          25,
			NeutralPct:           35,
			NegativePct:          40,
			PositiveCount:        36,
			NeutralCount:         51,
			NegativeCount:        58,
			NetSentiment:         -15,
			SampleQuote:          "อยากให้แจ้งจำนวนช่องจอดว่างแบบเรียลไทม์ก่อนขับเข้ามาจอด โดยเฉพาะอาคารจอดแล้วจรลาดพร้าวและคลองบางไผ่ช่วง 8 โมงเช้า",
			Summary:              "ผู้ใช้บริการอาคารจอดแล้วจรต้องการข้อมูลจำนวนช่องจอดว่างแบบเรียลไทม์ผ่านแอปและป้ายหน้าทางเข้า เนื่องจากช่วง 07:30–08:30 น. มักเต็มเร็ว ขณะที่กลุ่มที่ชื่นชมระบุว่าค่าจอดสำหรับผู้ใช้รถไฟฟ้ามีราคาเหมาะสมและปลอดภัย",
			DetectedKeywords:     []string{"ที่จอดรถ", "ช่องจอดว่าง", "เรียลไทม์", "จอดแล้วจร", "เต็มเร็ว", "ค่าจอด"},
			ClassificationReason: "ระบบตรวจพบคำเฉพาะเกี่ยวกับอาคารจอดรถ เช่น “ช่องจอดว่าง”, “เรียลไทม์”, “จอดแล้วจร”, “ที่จอดรถเต็ม”",
			Confidence:           "ควรตรวจทาน",
			ConfidenceNote:       "มีหลายโพสต์เป็นข้อเสนอแนะเชิงสร้างสรรค์กึ่งเป็นกลาง/กึ่งลบ แนะนำให้เจ้าหน้าที่ตรวจทานหมวดอารมณ์ซ้ำ",
			UpdatedAt:            ts,
			Posts: []models.VoicePostSample{
				{ID: "p-park-1", Text: "อยากให้แจ้งจำนวนช่องจอดว่างแบบเรียลไทม์ในแอปครับ ขับวนเข้าอาคารลาดพร้าวตอน 8 โมงเช้าแล้วเต็มหลายวันเลย", Date: "14 ธ.ค. 2569", Platform: "Facebook", Line: "สายสีน้ำเงิน", Sentiment: "negative", MatchedKeywords: []string{"ช่องจอดว่าง", "เรียลไทม์", "เต็ม"}},
				{ID: "p-park-2", Text: "อาคารจอดแล้วจรคลองบางไผ่จอดสะดวก ปลอดภัย ค่าจอดไม่แพงเลยถ้าแตะบัตรต่อรถไฟฟ้าสายสีม่วง", Date: "12 ธ.ค. 2569", Platform: "YouTube", Line: "สายสีม่วง", Sentiment: "positive", MatchedKeywords: []string{"จอดแล้วจร", "สะดวก", "ค่าจอดไม่แพง"}},
				{ID: "p-park-3", Text: "อาคารจอดรถสถานีแยกนนทบุรี 1 เปิดให้เข้าจอดได้ตั้งแต่กี่โมง และมีจุดชาร์จรถ EV กี่ช่องครับ", Date: "11 ธ.ค. 2569", Platform: "Pantip", Line: "สายสีม่วง", Sentiment: "neutral", MatchedKeywords: []string{"อาคารจอดรถ", "จุดชาร์จ"}},
				{ID: "p-park-4", Text: "ทางออกลานจอดรถช่วงเย็นรถติดคิวสแกนจ่ายเงินนิดหน่อย ถ้าเพิ่มช่องจ่ายอัตโนมัติจะดีมากครับ", Date: "8 ธ.ค. 2569", Platform: "X (Twitter)", Line: "สายสีน้ำเงิน", Sentiment: "negative", MatchedKeywords: []string{"ลานจอดรถ", "รอนาน"}},
			},
		},
	}
}
