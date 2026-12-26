"""Shares the Bridge state among the actions on every deck."""

import weakref

DISCONNECTED = {"connected": False, "reason": "", "lights": []}


def is_detached(action) -> bool:
    """Tells whether the app dropped an action.

    When a deck is unplugged, StreamController empties the page without calling
    on_removed_from_cache, so page membership is the only reliable sign.
    """
    page = action.page
    return page is None or action not in page.get_all_actions()


class Hub:
    """Must be used from the UI thread only.

    Listeners are held weakly and need an on_hue_state method.
    """

    def __init__(self):
        self.state = dict(DISCONNECTED)
        self._actions = weakref.WeakSet()
        self._views = weakref.WeakSet()

    def subscribe(self, action) -> None:
        """Adds an action. Subscribing again has no effect."""
        self._actions.add(action)

    def unsubscribe(self, action) -> None:
        self._actions.discard(action)

    def add_view(self, view) -> None:
        """Adds a listener that is not on a deck page."""
        self._views.add(view)

    def publish(self, state: dict) -> None:
        self.state = state
        for action in list(self._actions):
            if is_detached(action):
                self._actions.discard(action)
            else:
                action.on_hue_state()
        for view in list(self._views):
            view.on_hue_state()

    def disconnect(self, reason: str) -> None:
        """Marks the state as unknown, keeping the names for the selectors."""
        self.publish({**self.state, "connected": False, "reason": reason})

    def light(self, light_id: str | None) -> dict | None:
        return next((light for light in self.state["lights"] if light["id"] == light_id), None)


def light_status(state: dict, light: dict | None) -> str:
    """Returns "on", "off" or "unavailable". Unknown is never shown as off."""
    if not state["connected"] or light is None or not light["reachable"]:
        return "unavailable"
    return "on" if light["on"] else "off"


def light_labels(lights: list[dict]) -> list[str]:
    """Names lights by room, adding part of the ID where that is ambiguous."""
    labels = [f"{light['name']} ({light['room']})" if light.get("room") else light["name"] for light in lights]
    return [
        f"{label} [{light['id'][:8]}]" if labels.count(label) > 1 else label
        for label, light in zip(labels, lights, strict=True)
    ]
