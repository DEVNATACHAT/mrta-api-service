"""Read-only, role-aware tools exposed to the demo LLM agent."""
from __future__ import annotations

import csv
import json
import re
import sqlite3
from pathlib import Path
from urllib.parse import quote

HERE = Path(__file__).resolve().parent
DB_PATH = HERE / "mrta_demo.sqlite"
SOURCE = Path(__import__("os").environ.get("MRTA_SOURCE_ROOT", r"C:\Users\curse\Downloads\MRTA-wiki\MRTA-wiki"))
ROLE_TABLES = {"viewer": {"public"}, "analyst": {"public", "internal"}, "admin": {"public", "internal", "confidential"}}
ROLES = set(ROLE_TABLES)
COLUMN_TH = {
 "ridership_daily":{"service_date":"วันที่ให้บริการ","line":"รหัสสายรถไฟฟ้า","passengers":"จำนวนผู้โดยสาร"},
 "ridership_monthly":{"year_ce":"ปี ค.ศ.","year_be":"ปี พ.ศ.","month":"เดือน 1–12","line":"รหัสสายรถไฟฟ้า","passengers":"จำนวนผู้โดยสาร"},
 "ridership_station_yearly":{"year_be":"ปี พ.ศ.","line":"รหัสสายรถไฟฟ้า","station_code":"รหัสสถานี","station_name":"ชื่อสถานี","entry_count":"ผู้โดยสารขาเข้า","exit_count":"ผู้โดยสารขาออก"},
 "revenue_monthly":{"year_ce":"ปี ค.ศ.","year_be":"ปี พ.ศ.","month":"เดือน 1–12","line":"รหัสสายรถไฟฟ้า","revenue_million_baht":"รายได้ (ล้านบาท)"},
 "operations_monthly":{"year_ce":"ปี ค.ศ.","year_be":"ปี พ.ศ.","month":"เดือน 1–12","line":"รหัสสายรถไฟฟ้า","trips":"เที่ยวเดินรถ","timetable_trips":"เที่ยวตามตาราง","actual_trips":"เที่ยวที่ให้บริการ","punctuality_pct":"ความตรงต่อเวลา (%)","avg_speed_kmh":"ความเร็วเฉลี่ย (กม./ชม.)"},
 "fare_rates":{"line":"รหัสสายรถไฟฟ้า","origin_code":"รหัสสถานีต้นทาง","origin_name":"สถานีต้นทาง","destination_code":"รหัสสถานีปลายทาง","destination_name":"สถานีปลายทาง","passenger_type":"ประเภทผู้โดยสาร","fare_baht":"ค่าโดยสาร (บาท)"},
 "stations":{"line":"รหัสสายรถไฟฟ้า","station_code":"รหัสสถานี","station_name":"ชื่อสถานี"},
 "complaints":{"complaint_id":"รหัสรายการ","fiscal_year_be":"ปีงบประมาณ พ.ศ.","month":"เดือน 1–12","line":"รหัสสายรถไฟฟ้า","channel_type":"ประเภทช่องทาง","channel_name":"ช่องทาง","category":"หมวดเรื่อง","product_service":"ผลิตภัณฑ์/บริการ","type":"ประเภทเรื่อง","stakeholder":"กลุ่มผู้ติดต่อ"},
 "project_budget":{"plan_type":"ประเภทแผน KM/AP/IM/SM","year_ce":"ปี ค.ศ.","project_code":"รหัสโครงการ","project_name":"ชื่อโครงการ","budget_baht":"งบประมาณ (บาท)","status":"สถานะ"},
 "project_progress":{"plan_type":"ประเภทแผน KM/IM/SM","year_ce":"ปี ค.ศ.","quarter":"ไตรมาส","project_code":"รหัสโครงการ","project_name":"ชื่อโครงการ","target_pct":"เป้าหมาย (%)","result_pct":"ผลจริง (%)"},
 "procurement":{"year_be":"ปีงบประมาณ พ.ศ.","plan_code":"รหัสแผน","item_name":"ชื่อรายการ","budget":"งบประมาณ (บาท)","median_price":"ราคากลาง (บาท)","contract_price":"ราคาสัญญา (บาท)","method":"วิธีจัดซื้อ","winner":"ผู้ชนะ","contract_no":"เลขที่สัญญา"},
 "procurement_plans":{"year_be":"ปีงบประมาณ พ.ศ.","plan_code":"รหัสแผน","item_name":"ชื่อรายการ","budget":"งบประมาณ (บาท)","expected_month":"เดือนที่คาดว่าจะจัดซื้อ"},
 "headcount":{"department":"ฝ่าย","active_count":"จำนวนพนักงานที่ยังปฏิบัติงาน"},
 "promotions":{"title":"ชื่อโปรโมชัน","start_date":"วันเริ่มต้น","end_date":"วันสิ้นสุด","description":"รายละเอียด"}
}


def _conn(role="viewer", include_catalog=False):
    if role not in ROLES: raise ValueError("role must be viewer, analyst, or admin")
    db_uri = "file:" + quote(DB_PATH.resolve().as_posix(), safe="/:") + "?mode=ro"
    con = sqlite3.connect(db_uri, uri=True, timeout=5)
    allowed = {r[0] for r in con.execute("SELECT table_name FROM _catalog WHERE classification IN (%s)" % ",".join("?" for _ in ROLE_TABLES[role]), tuple(ROLE_TABLES[role]))}
    if include_catalog: allowed.add("_catalog")
    actions = {sqlite3.SQLITE_SELECT, sqlite3.SQLITE_READ, sqlite3.SQLITE_FUNCTION}

    def authorize(action, arg1, arg2, db, trigger):
        if action not in actions: return sqlite3.SQLITE_DENY
        if action == sqlite3.SQLITE_READ and arg1 not in allowed: return sqlite3.SQLITE_DENY
        return sqlite3.SQLITE_OK

    con.set_authorizer(authorize)
    con.set_progress_handler(lambda: 1, 500_000)
    return con


def list_tables(role="viewer"):
    from build_db import SCHEMAS
    con = _conn(role, include_catalog=True)
    try:
        rows = con.execute("SELECT table_name,title_th,classification,description FROM _catalog ORDER BY table_name").fetchall()
        rows = [r for r in rows if r[2] in ROLE_TABLES[role]]
        return [{"table_name":r[0],"title_th":r[1],"classification":r[2],"description":r[3],"columns":[{"name":x.split()[0],"description_th":COLUMN_TH.get(r[0],{}).get(x.split()[0],"ข้อมูลตามคอลัมน์ "+x.split()[0])} for x in SCHEMAS[r[0]][0].split(", ")]} for r in rows]
    finally: con.close()


def query_sql(sql, role="viewer"):
    sql = str(sql).strip()
    if not re.match(r"^(SELECT|WITH)\b", sql, re.I) or ";" in sql or "--" in sql or "/*" in sql:
        return {"error":"อนุญาตเฉพาะ SELECT/WITH คำสั่งเดียวเท่านั้น"}
    con = None
    try:
        con = _conn(role)
        cur = con.execute(sql)
        cols = [x[0] for x in cur.description or []]
        rows = cur.fetchmany(201)
        if len(rows)>200: rows=rows[:200]
        return {"columns":cols,"rows":[list(r) for r in rows],"row_count":len(rows)}
    except sqlite3.DatabaseError as exc:
        msg=str(exc)
        denied=re.search(r"no such table: ([\w.]+)|access to ([\w.]+)\.[\w]+ is prohibited",msg,re.I)
        if "prohibited" in msg.lower() and denied:
            table=denied.group(1) or denied.group(2)
            return {"error":f"ไม่มีสิทธิ์เข้าถึงตาราง {table}"}
        return {"error":"SQL ไม่ผ่านการตรวจสอบหรือทำงานไม่สำเร็จ: "+msg[:240]}
    finally:
        if con: con.close()


def _bigrams(text):
    compact=re.sub(r"\s+","",str(text).lower())
    if len(compact)<2: return {compact} if compact else set()
    return {compact[i:i+2] for i in range(len(compact)-1)}


def _documents():
    docs=[]
    bundled=HERE/"docs"
    root=bundled if bundled.exists() else SOURCE/"demo-data"/"docs"
    if not root.exists(): return docs
    for path in root.glob("*.md"):
        text=path.read_text(encoding="utf-8-sig")
        meta=re.search(r"(?ms)^---\s*\n(.*?)\n---\s*\n",text)
        # Fail closed: an unclassified document is excluded from AI retrieval.
        classification="secret"
        title=path.stem
        if meta:
            cm=re.search(r"(?m)^classification:\s*(\w+)",meta.group(1))
            tm=re.search(r"(?m)^title:\s*(.+)$",meta.group(1))
            if cm: classification=cm.group(1).lower()
            if tm: title=tm.group(1).strip()
        if classification=="secret": continue
        body=re.sub(r"(?ms)^---.*?---\s*", "", text, count=1).strip()
        docs.append({"doc_id":path.name,"title":title,"classification":classification,"content":body})
    return docs


def search_docs(query, top_k=3, role="viewer"):
    qgrams=_bigrams(query)
    docs=_documents()
    allowed=ROLE_TABLES.get(role, set())
    docs=[d for d in docs if d["classification"] in allowed]
    results=[]
    for doc in docs:
        for para in re.split(r"\n+",doc["content"]):
            para=para.strip(" #-*\t")
            if not para: continue
            grams=_bigrams(para); score=len(qgrams & grams)/max(1,len(qgrams | grams))
            if score: results.append((score,{"doc_id":doc["doc_id"],"title":doc["title"],"classification":doc["classification"],"snippet":para[:500]}))
    # Promotions are public tabular documents and searchable with the same bigram method.
    res=query_sql("SELECT title,start_date,end_date,description FROM promotions",role)
    if "rows" in res:
        for title,start,end,desc in res["rows"]:
            snippet=f"{title} ({start} ถึง {end}): {desc}"
            grams=_bigrams(snippet); score=len(qgrams & grams)/max(1,len(qgrams | grams))
            if score: results.append((score,{"doc_id":"promotions","title":"โปรโมชัน","classification":"public","snippet":snippet[:500]}))
    results.sort(key=lambda x:x[0],reverse=True)
    return [item for _,item in results[:max(1,min(int(top_k),10))]]


TOOL_SCHEMAS = [
 {"type":"function","function":{"name":"list_tables","description":"แสดงตารางที่บทบาทนี้เข้าถึงได้ พร้อมคอลัมน์และคำอธิบายภาษาไทย","parameters":{"type":"object","properties":{},"additionalProperties":False}}},
 {"type":"function","function":{"name":"query_sql","description":"Query ข้อมูลด้วย SQL SELECT/WITH แบบ read-only เท่านั้น","parameters":{"type":"object","properties":{"sql":{"type":"string","description":"คำสั่ง SQL SELECT หรือ WITH หนึ่งคำสั่ง"}},"required":["sql"],"additionalProperties":False}}},
 {"type":"function","function":{"name":"search_docs","description":"ค้นหาเอกสารนโยบาย/ขั้นตอน/โปรโมชันด้วย Thai character bigram; ไม่ใช้ embedding","parameters":{"type":"object","properties":{"query":{"type":"string"},"top_k":{"type":"integer","minimum":1,"maximum":10}},"required":["query"],"additionalProperties":False}}},
]


def call_tool(name,args,role):
    if name=="list_tables": return list_tables(role)
    if name=="query_sql": return query_sql(args.get("sql",""),role)
    if name=="search_docs": return search_docs(args.get("query",""),args.get("top_k",3),role)
    return {"error":"unknown tool"}
