# ปัญหาที่ฝังไว้ใน csv-dirty/ (Flow 3 ต้องจับได้ครบ)

- แถวซ้ำ: MRTBlueLineDailyPassengerID = 101 ปรากฏ 2 ครั้ง
- ค่าว่าง: MRTBlueLineDailyPassengerID = 201 ไม่มีจำนวนผู้โดยสาร (คอลัมน์ห้ามว่าง)
- ปีผิดระบบ: MRTBlueLineDailyPassengerID = 301 ใส่ปี ค.ศ. แทน พ.ศ.
- ค่าติดลบ: MRTBlueLineDailyPassengerID = 401 จำนวนผู้โดยสาร -1520
- ค่าผิดปกติ: MRTBlueLineDailyPassengerID = 501 จำนวนผู้โดยสารสูงกว่าปกติ 10 เท่า
- ชื่อเดือนแบบย่อ: MRTBlueLineDailyPassengerID = 601 ใช้ 'ต.ค.' แทนชื่อเต็ม
