#!/usr/bin/env python3
"""Smoke test: OpenAI Python SDK Chat Completions against Anthropic route on Agent-Smith."""

from __future__ import annotations

import os
import sys

try:
    from openai import OpenAI
except ImportError:
    print("Install the OpenAI SDK: pip install openai", file=sys.stderr)
    sys.exit(1)


BASE_URL = os.environ.get("GATEWAY_BASE_URL", "http://localhost:8081/v1")
TENANT_ID = os.environ.get("GATEWAY_TENANT_ID", "acme")
ROUTE_ID = os.environ.get("GATEWAY_ROUTE_ID", "haiku")


def main() -> int:
    client = OpenAI(
        base_url=BASE_URL,
        api_key="dummy",
        default_headers={
            "X-Tenant-ID": TENANT_ID,
            "X-Gateway-Route": ROUTE_ID,
        },
    )

    print("== anthropic route via chat completions ==")
    completion = client.chat.completions.create(
        model="claude-3-haiku-20240307",
        messages=[{"role": "user", "content": "Say hello in one word."}],
        max_tokens=64,
    )

    content = completion.choices[0].message.content
    if not content:
        print("expected assistant content", file=sys.stderr)
        return 1

    print("assistant:", content)
    print("\nAnthropic route smoke passed")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
