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

    def test_soft_delete_denial_matrix_includes_approval(self):
        tree = ast.parse(SOURCE.read_text())
        lists = [ast.literal_eval(node.iter) for node in ast.walk(tree)
                 if isinstance(node, ast.For) and isinstance(node.target, ast.Name)
                 and node.target.id == 'table' and isinstance(node.iter, ast.List)
                 and all(isinstance(item, ast.Constant) for item in node.iter.elts)]
        self.assertTrue(any('starter_tunnel_agent_approvals' in names for names in lists))

    def test_health_inventory_and_full_rows_remain_closed(self):
        _, names = snapshot_contract()
        for table in ['starter_tunnel_health_capacity', 'starter_tunnel_health_profiles',
                      'starter_tunnel_health_delegations', 'starter_tunnel_health_samples']:
            with self.subTest(table=table):
                self.assertEqual(names.count(table), 1)
                with self.assertRaisesRegex(AssertionError, 'snapshot inventory drift'):
                    self.execute([name for name in names if name != table])
                before, _ = self.execute(names)
                rows = {name: '[]' for name in names}
                rows[table] = '[{"entire":"changed-row","unknownColumn":1}]'
                after, _ = self.execute(names, rows)
                self.assertNotEqual(before[table], after[table])

    def test_capacity_grants_only_read_and_lock(self):
        tree = ast.parse(SOURCE.read_text())
        queries = [node.value for node in ast.walk(tree) if isinstance(node, ast.Constant)
                   and isinstance(node.value, str) and 'starter_tunnel_health_capacity' in node.value]
        probes = [ast.literal_eval(node.iter) for node in ast.walk(tree)
                  if isinstance(node, ast.For) and isinstance(node.target, ast.Name)
                  and node.target.id == 'query' and isinstance(node.iter, ast.List)]
        self.assertIn(['SELECT * FROM starter_tunnel_entries LIMIT 0',
                       'SELECT * FROM starter_tunnel_agent_catalog LIMIT 0',
                       'SELECT * FROM starter_tunnel_health_capacity LIMIT 0',
                       'UPDATE starter_tunnel_health_capacity SET id=id WHERE FALSE'], probes)
        # Its schema has no tenant_id: each permission check must be executable
        # against the real table, rather than failing on a nonexistent column.
        for expected in ['SELECT * FROM starter_tunnel_health_capacity LIMIT 0',
                         'INSERT INTO starter_tunnel_health_capacity(id) VALUES(1)',
                         'UPDATE starter_tunnel_health_capacity SET id=id WHERE FALSE',
                         'DELETE FROM starter_tunnel_health_capacity WHERE FALSE']:
            self.assertIn(expected, queries)

    def test_agent_catalog_is_exact_fully_hashed_and_read_only(self):
        _, names = snapshot_contract()
        table = 'starter_tunnel_agent_catalog'
        self.assertEqual(names.count(table), 1)
        with self.assertRaisesRegex(AssertionError, 'snapshot inventory drift'):
            self.execute([name for name in names if name != table])
        before, _ = self.execute(names)
        rows = {name: '[]' for name in names}
        rows[table] = '[{"revision":2,"manifest":"full"}]'
        after, _ = self.execute(names, rows)
        self.assertNotEqual(before[table], after[table])
        tree = ast.parse(SOURCE.read_text())
        queries = [node.value for node in ast.walk(tree) if isinstance(node, ast.Constant)
                   and isinstance(node.value, str)]
        for expected in ['SELECT * FROM starter_tunnel_agent_catalog LIMIT 0',
                         'INSERT INTO starter_tunnel_agent_catalog(id) VALUES(1)',
                         'UPDATE starter_tunnel_agent_catalog SET id=id WHERE FALSE',
                         'DELETE FROM starter_tunnel_agent_catalog WHERE FALSE']:
            self.assertIn(expected, queries)


if __name__ == '__main__':
    unittest.main()
