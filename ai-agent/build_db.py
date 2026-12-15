"""Build a privacy-safe SQLite demo database from MRTA-wiki synthetic CSVs."""
from __future__ import annotations

import csv
import json
import os
import re
import sqlite3
from collections import Counter, defaultdict
from datetime import date
from pathlib import Path

HERE = Path(__file__).resolve().parent
SOURCE = Path(os.environ.get("MRTA_SOURCE_ROOT", r"C:\Users\curse\Downloads\MRTA-wiki\MRTA-wiki"))
DB_PATH = HERE / "mrta_demo.sqlite"
BY_NO = {}
MONTHS = {name: i for i, name in enumerate(("มกราคม กุมภาพันธ์ มีนาคม เมษายน พฤษภาคม มิถุนายน กรกฎาคม สิงหาคม กันยายน ตุลาคม พฤศจิกายน ธันวาคม").split(), 1)}
LINE_NAMES = {"blue": "สีน้ำเงิน", "purple": "สีม่วง", "yellow": "สีเหลือง", "pink": "สีชมพู"}
SCHEMAS = {
    "ridership_daily": ("service_date TEXT, line TEXT, passengers INTEGER", "public", "ผู้โดยสารรายวันแยกสายรถไฟฟ้า"),
    "ridership_monthly": ("year_ce INTEGER, year_be INTEGER, month INTEGER, line TEXT, passengers INTEGER", "public", "ผู้โดยสารรายเดือนแยกสายรถไฟฟ้า"),
    "ridership_station_yearly": ("year_be INTEGER, line TEXT, station_code TEXT, station_name TEXT, entry_count INTEGER, exit_count INTEGER", "public", "ผู้โดยสารเข้าออกแยกสถานีและปี"),
    "revenue_monthly": ("year_ce INTEGER, year_be INTEGER, month INTEGER, line TEXT, revenue_million_baht REAL", "internal", "รายได้ค่าโดยสารรายเดือน (มีเฉพาะสายสีน้ำเงินและสีม่วง)"),
    "operations_monthly": ("year_ce INTEGER, year_be INTEGER, month INTEGER, line TEXT, trips INTEGER, timetable_trips INTEGER, actual_trips INTEGER, punctuality_pct REAL, avg_speed_kmh REAL", "public", "สรุปผลการเดินรถรายเดือน"),
    "fare_rates": ("line TEXT, origin_code TEXT, origin_name TEXT, destination_code TEXT, destination_name TEXT, passenger_type TEXT, fare_baht REAL", "public", "อัตราค่าโดยสารจำลองระหว่างสถานี"),
    "stations": ("line TEXT, station_code TEXT, station_name TEXT", "public", "สถานีรถไฟฟ้าที่เปิดให้บริการ"),
    "complaints": ("complaint_id INTEGER, fiscal_year_be INTEGER, month INTEGER, line TEXT, channel_type TEXT, channel_name TEXT, category TEXT, product_service TEXT, type TEXT, stakeholder TEXT", "internal", "รายการสอบถามและร้องเรียนจำลอง"),
    "project_budget": ("plan_type TEXT, year_ce INTEGER, project_code TEXT, project_name TEXT, budget_baht REAL, status TEXT", "internal", "งบประมาณโครงการตามแผนงาน"),
    "project_progress": ("plan_type TEXT, year_ce INTEGER, quarter INTEGER, project_code TEXT, project_name TEXT, target_pct REAL, result_pct REAL", "internal", "ความก้าวหน้าโครงการรายไตรมาส"),
    "procurement": ("year_be INTEGER, plan_code TEXT, item_name TEXT, budget REAL, median_price REAL, contract_price REAL, method TEXT, winner TEXT, contract_no TEXT", "public", "ผลการจัดซื้อจัดจ้าง"),
    "procurement_plans": ("year_be INTEGER, plan_code TEXT, item_name TEXT, budget REAL, expected_month INTEGER", "public", "แผนการจัดซื้อจัดจ้าง"),
    "headcount": ("department TEXT, active_count INTEGER", "confidential", "จำนวนพนักงานที่ยังปฏิบัติงานรวมตามฝ่าย (ไม่มีข้อมูลรายบุคคล)"),
    "promotions": ("title TEXT, start_date TEXT, end_date TEXT, description TEXT", "public", "โปรโมชันจำลอง"),
}
TABLE_TITLES = {
    "ridership_daily":"ผู้โดยสารรายวัน", "ridership_monthly":"ผู้โดยสารรายเดือน", "ridership_station_yearly":"ผู้โดยสารรายสถานีรายปี",
    "revenue_monthly":"รายได้ค่าโดยสารรายเดือน", "operations_monthly":"ผลการเดินรถรายเดือน", "fare_rates":"อัตราค่าโดยสาร",
    "stations":"สถานีที่เปิดให้บริการ", "complaints":"เรื่องสอบถามและร้องเรียน", "project_budget":"งบประมาณโครงการ",
    "project_progress":"ผลความก้าวหน้าโครงการ", "procurement":"ผลจัดซื้อจัดจ้าง", "procurement_plans":"แผนจัดซื้อจัดจ้าง",
    "headcount":"จำนวนพนักงานรวมตามฝ่าย", "promotions":"โปรโมชัน"
}


def rows(no: int):
    entry = BY_NO[no]
    path = SOURCE / entry["file"]
    with path.open("r", encoding="utf-8-sig", newline="") as f:
        yield from csv.DictReader(f)


def num(v, default=0):
    if v is None or str(v).strip() == "":
        return default
    return float(str(v).replace(",", ""))


def month(v):
    s = str(v or "").strip()
    if s.isdigit(): return int(s)
    if s in MONTHS: return MONTHS[s]
    return MONTHS.get(s.replace(".", ""), 0)


def line(v):
    s = str(v or "").lower()
    for code, thai in LINE_NAMES.items():
        if code in s or thai in s: return code
    return ""


def year(v, be=False):
    y = int(float(v))
    return y + 543 if be and y < 2400 else y


def insert(conn, table, values):
    if not values: return
    cols = ",".join(part.split()[0] for part in SCHEMAS[table][0].split(", "))
    marks = ",".join("?" for _ in values[0])
    conn.executemany(f"INSERT INTO {table} ({cols}) VALUES ({marks})", values)


def build():
    if not (SOURCE / "demo-data" / "catalog.json").exists():
        raise FileNotFoundError(f"MRTA source folder not found: {SOURCE}; set MRTA_SOURCE_ROOT")
    catalog = json.loads((SOURCE / "demo-data" / "catalog.json").read_text(encoding="utf-8-sig"))
    BY_NO.clear()
    BY_NO.update({int(d["dataset_no"]): d for d in catalog})
    if DB_PATH.exists(): DB_PATH.unlink()
    conn = sqlite3.connect(DB_PATH)
    conn.execute("PRAGMA journal_mode=DELETE")
    for name, (columns, _, _) in SCHEMAS.items():
        conn.execute(f"CREATE TABLE {name} ({columns})")
    conn.execute("CREATE TABLE _catalog (table_name TEXT PRIMARY KEY, title_th TEXT, classification TEXT, description TEXT)")
    for name, (_, classification, description) in SCHEMAS.items():
        conn.execute("INSERT INTO _catalog VALUES (?,?,?,?)", (name, TABLE_TITLES[name], classification, description))

    data = defaultdict(list)
    for no, code in zip(range(22, 26), ("blue", "purple", "yellow", "pink")):
        for r in rows(no):
            y = year(r[next(k for k in r if k.endswith("Year"))], be=True)
            m = month(r[next(k for k in r if k.endswith("Month"))])
            d = int(float(r[next(k for k in r if k.endswith("Date"))]))
            data["ridership_daily"].append((date(y - 543, m, d).isoformat(), code, int(num(r[next(k for k in r if k.endswith("Total"))]))))
    for no, code in zip(range(26, 30), ("blue", "purple", "yellow", "pink")):
        for r in rows(no):
            y = year(r[next(k for k in r if k.endswith("Year"))], be=True)
            m = month(r[next(k for k in r if k.endswith("Month"))])
            count = int(num(r[next(k for k in r if k.endswith("Total"))]))
            data["ridership_monthly"].append((y - 543, y, m, code, count))
    for no, code in zip(range(30, 34), ("blue", "purple", "yellow", "pink")):
        for r in rows(no):
            y = year(r[next(k for k in r if k.endswith("Year"))], be=True)
            val = list(r.values())
            data["ridership_station_yearly"].append((y, code, val[3], val[4], int(num(val[5])), int(num(val[6]))))
    for no, code in ((16,"blue"),(17,"purple")):
        for r in rows(no):
            v=list(r.values()); y=year(v[2], be=True); data["revenue_monthly"].append((y-543,y,month(v[3]),code,num(v[4])))

    ops = {}
    for no, code in zip(range(34,38), ("yellow","purple","blue","pink")):
        for r in rows(no):
            v=list(r.values()); key=(code,year(v[2],be=True),month(v[3])); ops.setdefault(key,{})["trips"]=int(num(v[5]))
    for no, code in zip(range(38,42), ("blue","purple","yellow","pink")):
        for r in rows(no):
            v=list(r.values()); key=(code,year(v[2],be=True),month(v[3])); x=ops.setdefault(key,{})
            x.update(timetable=int(num(v[5])),actual=int(num(v[6])),punctuality=num(v[7]))
    for no, code in zip(range(43,47), ("blue","purple","yellow","pink")):
        for r in rows(no):
            v=list(r.values()); key=(code,year(v[2],be=True),month(v[3])); ops.setdefault(key,{})["speed"]=num(v[5])
    for (code,y,m),x in ops.items(): data["operations_monthly"].append((y-543,y,m,code,x.get("trips",0),x.get("timetable",0),x.get("actual",0),x.get("punctuality",0),x.get("speed",0)))

    station_names={}
    for r in rows(50):
        v=list(r.values()); code=line(v[1]); station_names[(code,v[2])]=v[3]; data["stations"].append((code,v[2],v[3]))
    for no, code in zip(range(18,22), ("yellow","pink","blue","purple")):
        for r in rows(no):
            v=list(r.values()); origin,dest=v[3],v[4]; typ=v[2]
            data["fare_rates"].append((code,origin,station_names.get((code,origin),origin),dest,station_names.get((code,dest),dest),typ,num(v[5])))
    for r in rows(55):
        v=list(r.values()); data["complaints"].append((int(num(v[0])),int(num(v[1])),month(v[2]),line(v[3]),v[4],v[5],v[6],v[7],v[8],v[9]))
    for no,ptype in ((3,"KM"),(5,"AP"),(6,"IM"),(8,"SM")):
        for r in rows(no):
            v=list(r.values()); data["project_budget"].append((ptype,int(num(v[1])),str(v[3]),v[4],num(v[5]),v[6]))
    for no,ptype in ((4,"KM"),(7,"IM"),(9,"SM")):
        for r in rows(no):
            v=list(r.values()); data["project_progress"].append((ptype,int(num(v[1])),int(num(v[2])),str(v[4]),v[5],num(v[6]),num(v[7])))
    for r in rows(15):
        v=list(r.values()); data["procurement"].append((int(num(v[1])),v[2],v[3],num(v[4]),num(v[5]),num(v[8]),v[6],v[7],v[10]))
    for r in rows(14):
        v=list(r.values()); data["procurement_plans"].append((int(num(v[1])),v[2],v[3],num(v[4]),int(num(v[5]))))
    # Aggregate active staff in memory; raw employee rows are never written to SQLite.
    staff=Counter()
    for r in rows(10):
        if r.get("EmployeeActiveStatus")=="Y": staff[r.get("EmployeeFullDepartmentTH") or "ไม่ระบุ"]+=1
    data["headcount"]=[(dept,count) for dept,count in staff.items()]
    for r in rows(1):
        v=list(r.values()); data["promotions"].append((v[3],v[7][:10],v[8][:10],v[5]))
    for table, values in data.items(): insert(conn,table,values)
    conn.commit(); conn.close()

    # Required build-time checks.
    conn=sqlite3.connect(DB_PATH)
    counts={t:conn.execute(f"SELECT count(*) FROM {t}").fetchone()[0] for t in SCHEMAS}
    assert counts["ridership_daily"]==2796, counts["ridership_daily"]
    target=conn.execute("SELECT sum(passengers) FROM ridership_daily WHERE line='purple' AND service_date LIKE '2026-10-%'").fetchone()[0]
    assert target==2094703, target
    diff=conn.execute("SELECT count(*) FROM (SELECT line,strftime('%Y',service_date) year,strftime('%m',service_date) month,sum(passengers) p FROM ridership_daily GROUP BY 1,2,3 EXCEPT SELECT line,CAST(year_ce AS TEXT),printf('%02d',month),passengers FROM ridership_monthly)").fetchone()[0]
    rev_diff=conn.execute("SELECT count(*) FROM (SELECT line,year_ce,month,passengers FROM ridership_monthly EXCEPT SELECT line,CAST(strftime('%Y',service_date) AS INTEGER),CAST(strftime('%m',service_date) AS INTEGER),sum(passengers) FROM ridership_daily GROUP BY 1,2,3)").fetchone()[0]
    assert diff==0 and rev_diff==0, (diff,rev_diff)
    fare=conn.execute("SELECT fare_baht FROM fare_rates WHERE line='purple' AND origin_code='PP01' AND destination_code='PP16' AND passenger_type LIKE '%ผู้ใหญ่%' LIMIT 1").fetchone()
    print("Phase 1: row counts",json.dumps(counts,ensure_ascii=False))
    print("purple 2026-10 passengers:",target)
    print("monthly == sum(daily): OK")
    print("purple PP01 -> PP16 adult fare:",fare[0] if fare else "NOT FOUND")
    assert fare and fare[0]==42, fare
    conn.close()


if __name__ == "__main__": build()
