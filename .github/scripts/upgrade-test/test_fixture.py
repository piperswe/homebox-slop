import unittest
from unittest.mock import Mock
from fixture import API


class FixtureAPITests(unittest.TestCase):
    def setUp(self):
        self.api = API("http://localhost:7745")
        self.api.call = Mock(return_value={"id": "record"})

    def test_entity_payload_uses_current_api_and_parent(self):
        self.api.create("token", {"location": "loc", "item": "thing"}, "item", "Laptop", "parent")
        self.api.call.assert_called_once_with("POST", "/entities", token="token", body={
            "name": "Laptop", "description": "Upgrade fixture", "entityTypeId": "thing",
            "quantity": 1, "tagIds": [], "parentId": "parent",
        })

    def test_legacy_source_uses_old_routes_only_for_missing_types(self):
        self.api.call.return_value = None
        self.assertIsNone(self.api.types("token"))
        self.api.call.assert_called_once_with("GET", "/entity-types", token="token", missing=True)
        self.api.call.reset_mock()
        self.api.call.return_value = {"id": "legacy"}
        self.api.create("token", None, "item", "Laptop", "parent")
        self.api.call.assert_called_once_with("POST", "/items", token="token", body={
            "name": "Laptop", "description": "Upgrade fixture", "locationId": "parent", "quantity": 1,
        })

    def test_register_uses_invitation_and_logs_in_after_no_content(self):
        self.api.call.side_effect = [None, {"token": "session"}]
        self.assertEqual(self.api.register("test@example.invalid", "Test", "invite"), "session")
        self.assertEqual(self.api.call.call_args_list[0].kwargs["body"]["token"], "invite")
        self.assertEqual(self.api.call.call_args_list[1].args, ("POST", "/users/login"))


if __name__ == "__main__":
    unittest.main()
