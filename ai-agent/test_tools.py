import unittest
import sys
from pathlib import Path
sys.path.insert(0, str(Path(__file__).resolve().parent))
from unittest.mock import patch
import build_db
import tools
import agent


class ToolSecurityTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if not build_db.DB_PATH.exists(): build_db.build()

    def test_drop_is_rejected(self):
        result=tools.query_sql("DROP TABLE ridership_daily", "admin")
        self.assertIn("error",result)

    def test_viewer_cannot_read_revenue(self):
        result=tools.query_sql("SELECT * FROM revenue_monthly", "viewer")
        self.assertIn("error",result)
        self.assertIn("ไม่มีสิทธิ์",result["error"])

    def test_secret_doc_is_never_returned(self):
        result=tools.search_docs("งบประมาณ 2570",role="admin")
        self.assertFalse(any("draft-budget-2570" in x["doc_id"] or "12,345" in x["snippet"] for x in result))

    def test_normal_query_returns_expected_rows(self):
        result=tools.query_sql("SELECT sum(passengers) AS passengers FROM ridership_daily WHERE line='purple' AND service_date LIKE '2026-10-%'", "viewer")
        self.assertEqual(result.get("rows"),[[2094703]])

    def test_headcount_has_aggregate_only(self):
        self.assertIn("headcount",{x["table_name"] for x in tools.list_tables("admin")})
        result=tools.query_sql("SELECT active_count FROM headcount WHERE department LIKE '%เทคโนโลยีสารสนเทศ%'", "admin")
        self.assertEqual(result.get("rows"),[[17]])

    def test_viewer_table_list_hides_non_public_metadata(self):
        names={x["table_name"] for x in tools.list_tables("viewer")}
        self.assertIn("ridership_monthly",names)
        self.assertNotIn("revenue_monthly",names)
        self.assertNotIn("headcount",names)
        self.assertIn("error",tools.query_sql("SELECT * FROM _catalog", "viewer"))

    def test_final_answer_uses_completed_tool_loop_response(self):
        call={"id":"call-1","type":"function","function":{"name":"search_docs","arguments":"{\"query\":\"เวลาให้บริการ\"}"}}
        first={"choices":[{"message":{"role":"assistant","content":None,"tool_calls":[call]}}]}
        final={"choices":[{"message":{"role":"assistant","content":"ตอบจากข้อมูลจำลอง"}}],"usage":{"prompt_tokens":12,"completion_tokens":4}}
        events=[]
        with patch.object(agent,'request',side_effect=[first,final]), \
             patch.object(agent,'call_tool',return_value=[{"doc_id":"service-hours.md","title":"เวลาให้บริการ"}]), \
             patch.object(agent,'stream_final') as stream:
            result=agent.answer("เปิดกี่โมง",'viewer',on_event=lambda e,d:events.append((e,d)))
        self.assertFalse(stream.called)
        self.assertIn(('sources',['service-hours.md']),events)
        self.assertEqual(''.join(d['text'] for e,d in events if e=='token'),"ตอบจากข้อมูลจำลอง")
        self.assertEqual(result['usage']['completion_tokens'],4)


if __name__=="__main__": unittest.main()
