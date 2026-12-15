# MRTA Data Portal Backend (`mrta-api-service`)

Backend API service ในภาษา **Go (Gin + GORM + PostgreSQL 16 + Redis 7 + Docker)** ออกแบบตาม `MRTA-wiki` (`80-design/mrta-api-service.md`) และรองรับ **ครบทั้ง 35 Endpoints** ตาม `docs/openapi.yaml` (OpenAPI 3.1)

## ฟีเจอร์หลัก
- **Authoritative Security & AuthN/AuthZ:**
  - ตรวจ JWT RS256 ผ่าน Keycloak JWKS (`keyfunc/v3` + `golang-jwt/v5`) พร้อม `iss`/`aud`/`exp` และโหมด Dev (`AUTH_MODE=dev` รองรับ `X-Demo-Role` / `Bearer demo:<role>`)
  - คุมสิทธิ์ 4 ชั้นความลับ (`public`, `internal`, `confidential`, `secret`) × 4 บทบาท (`viewer`, `analyst`, `data_owner`, `admin`) + Owner + Active Grants
  - **C5 Hard Rule:** ข้อมูลระดับ `secret` ถูกกัน 2 ชั้น (ไม่ index + filter ซ้ำทุก hit) และไม่เข้า RAG เด็ดขาดแม้เป็น `admin`
- **PII Masking (`X-Masked-Columns`):** ปกปิดข้อมูลส่วนบุคคล (`name`, `email`, `phone`, `date`, `other`) เป็น `●●●●` ทั้งใน Preview, Download (CSV UTF-8 BOM & XLSX) และ AI Context
- **API Conventions:** RFC 9457 (`application/problem+json`), `X-Request-Id`, `Accept-Language: th|en`, `Idempotency-Key` (24 ชม. + 409 เมื่อ body ต่าง), Rate Limit (120/นาที -> 429 + `Retry-After`), Maintenance Mode (503)
- **AI Chat SSE Streaming:** ส่ง event `meta` → `sources` → `token` → `done`/`error` + `: ping` ทุก 15 วิ + ยกเลิกทันทีเมื่อ client abort (บันทึก `status: cancelled`) + โควตารีเซ็ตเที่ยงคืน `Asia/Bangkok`
- **Audit Trail:** บันทึกทุก data preview/download, dashboard view, access approve/reject/revoke, role change, AI query, settings change + Export CSV UTF-8 BOM
- **Demo Mode (`DATA_SOURCE=demo`):** อ่านชุดข้อมูลจำลอง 43 ชุดจาก `demo-data/catalog.json`, `demo-data/csv/`, `docs/data-dictionary-columns.csv` และเอกสาร `demo-data/docs/` ได้ทันที
- **Production Adapters:** OpenMetadata, Trino (read-only + column whitelist + LIMIT), Superset (RLS Guest Token), Keycloak Admin API, Ollama / Ollama Cloud, Qdrant — ทุกตัวมี timeout และ Circuit Breaker

## วิธีรันด้วย Docker (ไม่ต้องติดตั้ง Go ในเครื่อง)

### แบบที่ 1: รันเฉพาะ API (Demo Mode — เร็วที่สุด)
```bash
make docker-run
# ตรวจสุขภาพระบบ:
curl http://localhost:8080/health
```

### แบบที่ 2: รันทั้ง Stack (API + PostgreSQL 16 + Redis 7 + Keycloak 26)
```bash
cp docker/.env.example docker/.env
make up
make ps
```
เปิด profile เสริม:
```bash
make up PROFILES="ai"         # เพิ่ม Ollama + Qdrant
make up PROFILES="ai data"    # เพิ่ม MinIO + Trino + Superset
```

### รัน Unit & End-to-End Tests ด้วย Docker
```bash
make docker-test
```

## ตัวอย่างการทดสอบ API (Dev Mode)
```bash
# ข้อมูลผู้ใช้ปัจจุบัน
curl -H "X-Demo-Role: admin" http://localhost:8080/v1/me

# ค้นหา Data Catalog (43 ชุดจาก demo-data/)
curl -H "X-Demo-Role: analyst" "http://localhost:8080/v1/datasets?q=สายสีน้ำเงิน"

# Preview ชุด confidential (analyst ไม่มี grant -> 403, admin -> 200 พร้อมปกปิด PII)
curl -i -H "X-Demo-Role: analyst" http://localhost:8080/v1/datasets/hr.employees/preview
curl -i -H "X-Demo-Role: admin" "http://localhost:8080/v1/datasets/hr.employees/preview?limit=5"

# ดาวน์โหลด CSV (UTF-8 BOM)
curl -H "X-Demo-Role: analyst" "http://localhost:8080/v1/datasets/ridership.blue_line_daily/download?format=csv" -o blue.csv
```
