#!/usr/bin/env python3
import tempfile
import unittest
from pathlib import Path
from unittest import mock

import update_currencies


class ParseCountryPageTests(unittest.TestCase):
    def test_parses_v5_response(self):
        countries, meta = update_currencies.parse_country_page({
            'data': {
                'objects': [{'names': {'common': 'Canada'}, 'currencies': []}],
                'meta': {'more': False, 'total': 1},
            }
        })

        self.assertEqual('Canada', countries[0]['names']['common'])
        self.assertFalse(meta['more'])

    def test_reports_api_error_message(self):
        with self.assertRaisesRegex(ValueError, 'API key is invalid'):
            update_currencies.parse_country_page({
                'errors': [{'message': 'API key is invalid'}]
            })

    def test_rejects_legacy_response(self):
        with self.assertRaisesRegex(ValueError, 'missing the data object'):
            update_currencies.parse_country_page({
                'success': False,
                'errors': [],
            })

    def test_requires_complete_pagination_metadata(self):
        with self.assertRaisesRegex(ValueError, 'total count'):
            update_currencies.parse_country_page({
                'data': {
                    'objects': [],
                    'meta': {'more': False},
                }
            })


class CurrencyPrecisionTests(unittest.TestCase):
    def test_default_iso_source_is_pinned(self):
        self.assertRegex(update_currencies.DEFAULT_ISO_4217_URL,
                         r"/[0-9a-f]{40}/data/codes-all\.csv$")

    def test_currency_metadata_matches_registry_precision(self):
        self.assertEqual(8, update_currencies.get_currency_decimals("btc", {}))
        self.assertEqual(0, update_currencies.get_currency_decimals("jpy", {}))
        self.assertEqual(18, update_currencies.get_currency_decimals("FIX", {"FIX": 20}))
        self.assertEqual(0, update_currencies.get_currency_decimals("FIX", {"FIX": -2}))
        self.assertEqual(12, update_currencies.get_currency_decimals("FIX", {"FIX": 12}))
        self.assertEqual(2, update_currencies.get_currency_decimals("FIX", {}))

    def test_generated_bitcoin_metadata_preserves_eight_digits(self):
        result = update_currencies.countries_to_currencies([{
            'names': {'common': 'Fixture'},
            'currencies': [{
                'code': 'BTC',
                'name': 'Bitcoin',
                'symbol': '₿',
            }],
        }], {'BTC': 2})
        self.assertEqual(8, result[0]['decimals'])


class CountriesToCurrenciesTests(unittest.TestCase):
    def test_converts_v5_currency_list(self):
        result = update_currencies.countries_to_currencies([
            {
                'names': {'common': 'Canada'},
                'currencies': [{
                    'code': 'CAD',
                    'name': 'Canadian dollar',
                    'symbol': '$',
                }],
            }
        ], {'CAD': 2})

        self.assertEqual([{
            'code': 'CAD',
            'local': 'Canada',
            'symbol': '$',
            'name': 'Canadian dollar',
            'decimals': 2,
        }], result)

    def test_prefers_canonical_currency_entries_for_duplicate_codes(self):
        result = update_currencies.countries_to_currencies([
            {
                'names': {'common': 'Denmark'},
                'currencies': [{
                    'code': 'DKK',
                    'name': 'Danish krone',
                    'symbol': 'kr.',
                }],
            },
            {
                'names': {'common': 'Greenland'},
                'currencies': [{
                    'code': 'DKK',
                    'name': 'krone',
                    'symbol': 'kr',
                }],
            },
            {
                'names': {'common': 'Norway'},
                'currencies': [{
                    'code': 'NOK',
                    'name': 'Norwegian krone',
                    'symbol': 'kr',
                }],
            },
            {
                'names': {'common': 'Svalbard and Jan Mayen'},
                'currencies': [{
                    'code': 'NOK',
                    'name': 'krone',
                    'symbol': 'kr',
                }],
            },
        ], {'DKK': 2, 'NOK': 2})

        deduped = {currency['code']: currency for currency in result}
        self.assertEqual('Danish krone', deduped['DKK']['name'])
        self.assertEqual('Denmark', deduped['DKK']['local'])
        self.assertEqual('Norwegian krone', deduped['NOK']['name'])
        self.assertEqual('Norway', deduped['NOK']['local'])

    def test_rejects_old_currency_object_shape(self):
        with self.assertRaisesRegex(ValueError, 'currencies must be a JSON list'):
            update_currencies.countries_to_currencies([
                {
                    'names': {'common': 'Canada'},
                    'currencies': {'CAD': {'name': 'Canadian dollar'}},
                }
            ], {})


    def test_rejects_falsey_non_list_currencies(self):
        for malformed in ({}, "", False, 0):
            with self.subTest(value=malformed), self.assertRaisesRegex(ValueError, 'currencies must be a JSON list'):
                update_currencies.countries_to_currencies([{'currencies': malformed}], {})
        self.assertEqual([], update_currencies.countries_to_currencies([{}, {'currencies': None}], {}))

    def test_canonicalizes_gbp_to_united_kingdom(self):
        rows = update_currencies.countries_to_currencies([
            {'names': {'common': 'United Kingdom'}, 'currencies': [{'code': 'GBP', 'name': 'British pound'}]},
            {'names': {'common': 'Wales'}, 'currencies': [{'code': 'GBP', 'name': 'Pound'}]},
        ], {'GBP': 2})
        self.assertEqual(['United Kingdom', 'United Kingdom'], [row['local'] for row in rows])
        self.assertEqual(['British pound', 'British pound'], [row['name'] for row in rows])


class CurrencySaveTests(unittest.TestCase):
    def test_failed_serialization_preserves_output(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'currencies.json'
            path.write_bytes(b'original')
            with self.assertRaises(TypeError):
                update_currencies.save_currencies([{}, object()], path)
            self.assertEqual(b'original', path.read_bytes())
            self.assertEqual([path], list(path.parent.iterdir()))

    def test_success_preserves_mode_and_writes_utf8(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / 'currencies.json'
            path.touch(mode=0o640)
            path.chmod(0o640)
            data = [{'currency': '£'}]
            update_currencies.save_currencies(data, path)
            self.assertEqual(data, update_currencies.load_existing(path))
            self.assertEqual(0o640, path.stat().st_mode & 0o777)
            self.assertEqual([path], list(path.parent.iterdir()))


class FetchCurrenciesTests(unittest.TestCase):
    class FakeResponse:
        def __init__(self, payload):
            self.payload = payload

        def raise_for_status(self):
            return None

        def json(self):
            return self.payload

    class FakeSession:
        def __init__(self, payloads):
            self.payloads = iter(payloads)
            self.calls = []

        def get(self, url, **kwargs):
            self.calls.append((url, kwargs))
            return FetchCurrenciesTests.FakeResponse(next(self.payloads))

    def fetch_with_pages(self, pages, iso_data=None):
        session = self.FakeSession(pages)
        with mock.patch.dict(update_currencies.os.environ, {
            update_currencies.API_KEY_ENV: 'test-key',
        }), mock.patch.object(update_currencies, 'create_session', return_value=session), \
                mock.patch.object(
                    update_currencies,
                    'fetch_iso_4217_data',
                    return_value=iso_data or {},
                ):
            return update_currencies.fetch_currencies(), session

    def test_unavailable_iso_metadata_aborts_before_country_fetch(self):
        session = mock.Mock()
        session.get.side_effect = update_currencies.requests.exceptions.Timeout
        with mock.patch.dict(update_currencies.os.environ, {update_currencies.API_KEY_ENV: 'test-key'}), \
                mock.patch.object(update_currencies, 'create_session', return_value=session):
            self.assertIsNone(update_currencies.fetch_currencies())
        session.get.assert_called_once()
        self.assertEqual(update_currencies.ISO_4217_URL, session.get.call_args.args[0])

    def test_iso_requires_valid_headings_and_numeric_metadata(self):
        session = mock.Mock()
        with mock.patch.object(update_currencies, 'create_session', return_value=session):
            for body in (b'other,columns\nKWD,3\n', b'AlphabeticCode,MinorUnit\nKWD,N.A.\n'):
                session.get.return_value.content = body
                self.assertIsNone(update_currencies.fetch_iso_4217_data())
            session.get.return_value.content = b'AlphabeticCode,MinorUnit\nKWD,3\nXXX,N.A.\n'
            self.assertEqual({'KWD': 3}, update_currencies.fetch_iso_4217_data())

    def test_fetches_every_page_with_authentication(self):
        pages = [
            {
                'data': {
                    'objects': [{
                        'names': {'common': 'Canada'},
                        'currencies': [{
                            'code': 'CAD',
                            'name': 'Canadian dollar',
                            'symbol': '$',
                        }],
                    }],
                    'meta': {'more': True, 'total': 2},
                }
            },
            {
                'data': {
                    'objects': [{
                        'names': {'common': 'Japan'},
                        'currencies': [{
                            'code': 'JPY',
                            'name': 'Japanese yen',
                            'symbol': '¥',
                        }],
                    }],
                    'meta': {'more': False, 'total': 2},
                }
            },
        ]
        result, session = self.fetch_with_pages(pages, {'CAD': 2})

        self.assertEqual(['CAD', 'JPY'], [currency['code'] for currency in result])
        self.assertEqual(2, len(session.calls))
        self.assertEqual('Bearer test-key', session.calls[0][1]['headers']['Authorization'])
        self.assertEqual(0, session.calls[0][1]['params']['offset'])
        self.assertEqual(1, session.calls[1][1]['params']['offset'])

    def test_missing_api_key_is_fatal_before_network_access(self):
        with mock.patch.dict(update_currencies.os.environ, {}, clear=True), \
                mock.patch.object(update_currencies, 'create_session') as create_session:
            result = update_currencies.fetch_currencies()

        self.assertIsNone(result)
        create_session.assert_not_called()

    def test_stops_when_more_is_true_after_reaching_total(self):
        result, session = self.fetch_with_pages([{
            'data': {
                'objects': [{
                    'names': {'common': 'Canada'},
                    'currencies': [],
                }],
                'meta': {'more': True, 'total': 1},
            }
        }])

        self.assertIsNone(result)
        self.assertEqual(1, len(session.calls))

    def test_rejects_total_changing_between_pages(self):
        country = {'names': {'common': 'Canada'}, 'currencies': []}
        result, session = self.fetch_with_pages([
            {
                'data': {
                    'objects': [country],
                    'meta': {'more': True, 'total': 3},
                }
            },
            {
                'data': {
                    'objects': [country],
                    'meta': {'more': False, 'total': 2},
                }
            },
        ])

        self.assertIsNone(result)
        self.assertEqual(2, len(session.calls))

    def test_rejects_final_count_mismatch(self):
        result, session = self.fetch_with_pages([{
            'data': {
                'objects': [{
                    'names': {'common': 'Canada'},
                    'currencies': [],
                }],
                'meta': {'more': False, 'total': 2},
            }
        }])

        self.assertIsNone(result)
        self.assertEqual(1, len(session.calls))

    def test_rejects_empty_page_when_more_is_true(self):
        result, session = self.fetch_with_pages([{
            'data': {
                'objects': [],
                'meta': {'more': True, 'total': 1},
            }
        }])

        self.assertIsNone(result)
        self.assertEqual(1, len(session.calls))


if __name__ == '__main__':
    unittest.main()
