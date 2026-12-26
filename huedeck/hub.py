"""Shares the Bridge state among the actions on every deck."""

import weakref

DISCONNECTED = {"connected": False, "reason": "", "targets": []}

LIGHT = "light"
GROUP = "grouped_light"
SCENE = "scene"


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

    def target(self, target_id: str | None) -> dict | None:
        return next((target for target in self.state["targets"] if target["id"] == target_id), None)


def target_status(state: dict, target: dict | None) -> str:
    """Returns "on", "off" or "unavailable". Unknown is never shown as off."""
    if not state["connected"] or target is None or not target["reachable"]:
        return "unavailable"
    return "on" if target["on"] else "off"


def target_labels(targets: list[dict], text) -> list[str]:
    """Names targets by place, adding part of the ID where that is ambiguous."""
    labels = [_label(target, text) for target in targets]
    return [
        f"{label} [{target['id'][:8]}]" if labels.count(label) > 1 else label
        for label, target in zip(labels, targets, strict=True)
    ]


def _label(target: dict, text) -> str:
    if target["type"] == GROUP:
        return f"{text('target.' + target['kind'])}: {target['name']}"
    if not target.get("area"):
        return target["name"]
    if target["type"] == SCENE:
        # A zone may have the name of a room, with scenes that also match.
        zone = f" ({text('target.zone')})" if target.get("kind") == "zone" else ""
        return f"{target['area']}{zone}: {target['name']}"
    return f"{target['name']} ({target['area']})"
