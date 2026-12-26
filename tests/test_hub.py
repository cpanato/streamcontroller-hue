import gc

from huedeck.hub import Hub, light_labels, light_status

LIGHT = {"id": "11111111-aaaa", "name": "Lamp", "room": "Office", "on": True, "reachable": True}


class Page:
    def __init__(self):
        self.actions = []

    def get_all_actions(self):
        return self.actions


class Action:
    def __init__(self, page):
        self.page = page
        self.calls = 0
        page.actions.append(self)

    def on_hue_state(self):
        self.calls += 1


def state(connected=True, **light):
    return {"connected": connected, "reason": "", "lights": [{**LIGHT, **light}]}


def test_repeated_subscription_notifies_once():
    hub, action = Hub(), Action(Page())
    for _ in range(3):
        hub.subscribe(action)
    hub.publish(state())
    assert action.calls == 1


def test_deck_unplugged_without_callback():
    """Five Mac/Linux switches leave exactly one live subscription."""
    hub, unplugged = Hub(), []
    for _ in range(5):
        page = Page()
        action = Action(page)
        hub.subscribe(action)
        hub.publish(state())
        page.actions = []  # What DeckController.delete does.
        unplugged.append(action)
    current = Action(Page())
    hub.subscribe(current)
    hub.publish(state(on=False))
    assert [action.calls for action in unplugged] == [1] * 5
    assert current.calls == 1
    assert len(hub._actions) == 1


def test_actions_are_not_kept_alive():
    hub, page = Hub(), Page()
    hub.subscribe(Action(page))
    page.actions = []
    gc.collect()
    assert len(hub._actions) == 0


def test_status_never_confuses_unknown_with_off():
    assert light_status(state(), LIGHT) == "on"
    assert light_status(state(), {**LIGHT, "on": False}) == "off"
    assert light_status(state(connected=False), {**LIGHT, "on": False}) == "unavailable"
    assert light_status(state(), {**LIGHT, "reachable": False}) == "unavailable"
    assert light_status(state(), None) == "unavailable"


def test_disconnect_keeps_names():
    hub = Hub()
    hub.publish(state())
    hub.disconnect("daemon")
    assert not hub.state["connected"]
    assert hub.light(LIGHT["id"])["name"] == "Lamp"


def test_duplicate_names_are_distinguishable():
    lights = [LIGHT, {**LIGHT, "id": "22222222-bbbb"}, {**LIGHT, "id": "3", "room": "Bedroom"}]
    assert light_labels(lights) == ["Lamp (Office) [11111111]", "Lamp (Office) [22222222]", "Lamp (Bedroom)"]
