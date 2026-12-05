"""Bridge handlers for the {{NAME}} extension process."""

from __future__ import annotations

import os
from typing import Any, Dict

from aicore_py_sdk import Context, serve


def greeting() -> str:
    """Read the GREETING setting the host injects as EXT_GREETING."""
    return os.environ.get("EXT_GREETING") or "Hello"


@serve.handler("echo")
def echo(ctx: Context, params: Any) -> Any:
    return params


@serve.handler("hello")
def hello(ctx: Context, params: Any) -> Dict[str, Any]:
    name = params.get("name") if isinstance(params, dict) else None
    ctx.progress(50, "composing greeting", stage="hello")
    message = f"{greeting()}, {name or 'world'}!"
    # bridge.events in manifest.json allow-lists this notification.
    ctx.notify("hello.done", {"message": message})
    return {"message": message}


if __name__ == "__main__":
    serve.run()
