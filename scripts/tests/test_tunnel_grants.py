"""Keep the independent PostgreSQL image verifier strict across Docker APIs."""
from pathlib import Path
import runpy
import unittest


matches = runpy.run_path(str(Path(__file__).resolve().parents[1] / 'verify-tunnel-grants.py'))['matches_config_field']


class ImageConfig(unittest.TestCase):
    def test_only_omitted_user_and_workdir_accept_empty_strings(self):
        for key in ('User', 'WorkingDir'):
            with self.subTest(key=key):
                self.assertTrue(matches({}, {}, key))
                self.assertTrue(matches({key: ''}, {}, key))
                self.assertFalse(matches({key: 'unexpected'}, {}, key))
                self.assertFalse(matches({key: ''}, {key: 'explicit'}, key))
                self.assertFalse(matches({}, {key: 'explicit'}, key))
        for key in ('Env', 'Entrypoint', 'Cmd', 'ExposedPorts', 'Labels', 'StopSignal'):
            with self.subTest(key=key):
                self.assertFalse(matches({key: ''}, {}, key))
                self.assertFalse(matches({key: []}, {}, key))
