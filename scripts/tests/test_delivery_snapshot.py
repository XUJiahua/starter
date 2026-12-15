"""Exact delivery snapshot contract without importing its resource allocator."""
import ast
import hashlib
from pathlib import Path
import unittest

SOURCE = Path(__file__).resolve().parents[1] / 'verify-delivery.py'


def snapshot_contract():
    tree = ast.parse(SOURCE.read_text())
    function = next(node for node in tree.body if isinstance(node, ast.FunctionDef) and node.name == 'snapshot')
    names = []
    for node in function.body:
        if isinstance(node, (ast.Assign, ast.AugAssign)) and isinstance(node.value, ast.List):
            names.extend(ast.literal_eval(node.value))
    return function, names


class DeliverySnapshot(unittest.TestCase):
    def execute(self, tables, rows=None):
        function, expected = snapshot_contract()
        rows = rows or {name: '[]' for name in expected}
        reads = []

        def scalar(query, database):
            self.assertEqual(database, 'owned-fixture')
            self.assertEqual(query, "SELECT tablename FROM pg_tables WHERE schemaname='public' ORDER BY tablename")
            return '\n'.join(tables)

        def sql(query, *, db):
            self.assertEqual(db, 'owned-fixture')
            matches = [name for name in expected if query == (
                "SELECT coalesce(json_agg(r ORDER BY row_to_json(r)::text)::text,'[]') "
                f"FROM (SELECT * FROM {name}) r")]
            self.assertEqual(len(matches), 1)
            reads.append(matches[0])
            return type('FixtureRows', (), {'stdout': rows[matches[0]].encode()})()

        namespace = {'scalar': scalar, 'sql': sql, 'hashlib': hashlib}
        exec(compile(ast.Module(body=[function], type_ignores=[]), str(SOURCE), 'exec'), namespace)
        return namespace['snapshot']('owned-fixture'), reads

    def test_approval_is_explicit_and_each_table_is_fully_hashed(self):
        _, names = snapshot_contract()
        self.assertEqual(names.count('starter_tunnel_agent_approvals'), 1)
        self.assertEqual(len(names), len(set(names)))
        rows = {name: '[{"entire":"row","extraColumn":1}]' for name in names}
        hashes, reads = self.execute(names, rows)
        self.assertEqual(set(reads), set(names))
        self.assertEqual(len(reads), len(names))
        for name in names:
            self.assertEqual(hashes[name], hashlib.sha256(rows[name].encode()).hexdigest())

    def test_unknown_table_still_rejected(self):
        _, names = snapshot_contract()
        with self.assertRaisesRegex(AssertionError, 'snapshot inventory drift'):
            self.execute(names + ['unexpected_owned_table'])

    def test_missing_approval_table_still_rejected(self):
        _, names = snapshot_contract()
        with self.assertRaisesRegex(AssertionError, 'snapshot inventory drift'):
            self.execute([name for name in names if name != 'starter_tunnel_agent_approvals'])

    def test_changed_approval_rows_break_restore_equality(self):
        _, names = snapshot_contract()
        before, _ = self.execute(names)
        rows = {name: '[]' for name in names}
        rows['starter_tunnel_agent_approvals'] = '[{"approved":false}]'
        after, _ = self.execute(names, rows)
        self.assertNotEqual(before, after)
        self.assertNotEqual(before['starter_tunnel_agent_approvals'], after['starter_tunnel_agent_approvals'])

    def test_default_off_denial_matrix_includes_approval(self):
        tree = ast.parse(SOURCE.read_text())
        lists = [ast.literal_eval(node.iter) for node in ast.walk(tree)
                 if isinstance(node, ast.For) and isinstance(node.target, ast.Name)
                 and node.target.id == 'table' and isinstance(node.iter, ast.List)
                 and all(isinstance(item, ast.Constant) for item in node.iter.elts)]
        self.assertTrue(any('starter_tunnel_agent_approvals' in names for names in lists))


if __name__ == '__main__':
    unittest.main()
