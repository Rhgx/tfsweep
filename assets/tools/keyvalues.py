"""Minimal KeyValues text parser for items_game.txt.

Keys are lowercased. A repeated block key merges into the earlier block and a repeated leaf key
overwrites the earlier value, which is how items_game is meant to be read for our purposes.
"""

import re

_BS = "\\"
_TOKEN_RE = re.compile(
    r'\s+|//[^\n]*|"((?:[^"' + _BS + _BS + r']|' + _BS + _BS + r'.)*)"|([{}])|([^\s{}"]+)'
)


def parse(text):
    root = {}
    stack = [root]
    key = None
    for m in _TOKEN_RE.finditer(text.lstrip("﻿")):
        quoted, brace, bare = m.groups()
        if brace == "{":
            cur = stack[-1]
            k = (key or "").lower()
            block = cur.get(k)
            if not isinstance(block, dict):
                block = {}
                cur[k] = block
            stack.append(block)
            key = None
        elif brace == "}":
            if len(stack) == 1:
                raise ValueError("unbalanced closing brace at offset %d" % m.start())
            stack.pop()
            key = None
        elif quoted is not None or bare is not None:
            tok = quoted if quoted is not None else bare
            if bare is not None and bare.startswith("[") and bare.endswith("]"):
                # Platform conditional such as [$WIN32]; items_game does not depend on them.
                continue
            if key is None:
                key = tok
            else:
                stack[-1][key.lower()] = tok
                key = None
    return root
