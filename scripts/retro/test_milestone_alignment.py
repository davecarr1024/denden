"""Run with python3 -B -m unittest test_milestone_alignment.py from this directory."""
import unittest

import milestone_alignment as review

REPO = review.REPO


class Alignment(unittest.TestCase):
    def setUp(self):
        self.data = review.parse(REPO / 'docs/alignment.md')

    def test_sources_and_waves(self):
        locations = review.validate(REPO, self.data)
        self.assertEqual(len(locations), 16)
        waves = review.plan(self.data)
        self.assertEqual(waves, review.plan(self.data))
        self.assertIn('document-edition', waves[0])
        self.assertIn('plan-selection', waves[0])
        self.assertEqual(waves[-1], ['bootstrap'])
        seen = set()
        for wave in waves:
            for key in wave:
                self.assertLessEqual(review.graph(self.data)[key], seen)
            seen.update(wave)
        self.assertEqual(seen, set(locations))

    def test_branch_and_counterevidence(self):
        self.assertEqual(review.plan(self.data, ['plan-selection']),
                         [['plan-selection'], ['worker-composition'], ['ordinary-delivery'],
                          ['sustained-work'], ['bootstrap']])
        self.assertEqual(review.plan(self.data, ['narrow-sample']),
                         [['narrow-sample'], ['history-coverage'], ['sustained-work'], ['bootstrap']])
        self.assertEqual(review.plan(self.data, ['review-rule', 'document-edition']),
                         [['document-edition', 'review-rule'], ['dependent-updates'],
                          ['knowledge-recovery'], ['bootstrap']])

    def test_missing_or_ambiguous_source(self):
        for text in ['## Elsewhere\nword', '## Target\nword\nword']:
            with self.assertRaises(ValueError):
                review.locate(text, 'target', 'word')

    def test_bad_graph(self):
        with self.assertRaisesRegex(ValueError, 'unknown changed key'):
            review.plan(self.data, ['unrecognized'])
        self.data['nodes']['plan-selection']['requires'] = ['unknown']
        with self.assertRaisesRegex(ValueError, 'unknown dependency'):
            review.plan(self.data)
        self.data['nodes']['plan-selection']['requires'] = ['bootstrap']
        with self.assertRaisesRegex(ValueError, 'cycle'):
            review.plan(self.data)
        self.data['nodes']['orphan'] = {}
        with self.assertRaisesRegex(ValueError, 'unreachable'):
            review.plan(self.data)

    def test_duplicate_keys(self):
        with self.assertRaisesRegex(ValueError, 'duplicate'):
            review.unique([('first', 1), ('first', 2)])
