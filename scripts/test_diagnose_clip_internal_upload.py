import unittest
from diagnose_clip_internal_upload import diagnostics
class DiagnosticTests(unittest.TestCase):
    def test_redaction(self):
        rows=diagnostics("error ITMS-12345 at /Users/ted/a/b\nerror Authorization: bearer xyz\nerror account t@example.com\nerror see https://example.com/private")
        self.assertEqual(len(rows),3)
        self.assertTrue(all("ted" not in r and "example.com" not in r and "xyz" not in r for r in rows))
        self.assertIn("ITMS-12345",rows[0])
if __name__=="__main__":unittest.main()
