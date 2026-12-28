"""A screen reader's view of moseygui, for scripts/gui-a11y.sh.

It reads moseygui's objects on the accessibility bus through pyatspi,
which is libatspi, the library that Orca uses
(docs/spec/accessibility.md §7). A test tool only.

usage: python3 -I a11y-client.py tree
       python3 -I a11y-client.py press ROLE NAME-PREFIX
       python3 -I a11y-client.py text ROLE NAME-PREFIX
       python3 -I a11y-client.py describe ROLE NAME-PREFIX
       python3 -I a11y-client.py caret ROLE NAME-PREFIX
       python3 -I a11y-client.py before-caret ROLE NAME-PREFIX
       python3 -I a11y-client.py rows ROLE NAME-PREFIX NEEDLE
       python3 -I a11y-client.py focused
       python3 -I a11y-client.py listen FILE

  tree   prints each object of each application moseygui, one a line:
         the depth as spaces, the role, the name in quotes, the states,
         and the text, if it has a Text interface.
  press  does the first action of the first object with the role and a
         name that starts with NAME-PREFIX. It prints the result.
  text   prints the text of that object.
  describe
         prints the description of that object.
  caret  prints the caret offset of that object's text.
  before-caret
         prints the text of that object's caret line, up to the caret.
  rows   prints the line (LINE granularity) at the first offset of
         NEEDLE in that object's text, then the line that starts where
         it ends, each as "START END TEXT" with the text in repr form.
  focused
         prints the role and the name of the object with the focused
         state, as Orca's locus of focus.
  listen writes each text-changed and text-caret-moved event of
         moseygui to FILE, one a line, until it is stopped: the type,
         the two numbers and the data. It writes "listening" first.

It ends with 1 when moseygui or the object is not there.
"""

import sys

import pyatspi
from gi.repository import Atspi


def apps():
    # Each moseygui process is an application of its own: the hosts list
    # and a session's window can both be open.
    desktop = pyatspi.Registry.getDesktop(0)
    found = []
    for i in range(desktop.childCount):
        a = desktop.getChildAtIndex(i)
        if a is not None and a.name == "moseygui":
            found.append(a)
    if not found:
        sys.exit("a11y-client: no application moseygui on the bus")
    return found


def walk_all():
    for a in apps():
        yield from walk(a)


def walk(obj, depth=0):
    yield obj, depth
    for i in range(obj.childCount):
        child = obj.getChildAtIndex(i)
        if child is not None:
            yield from walk(child, depth + 1)


def text_of(obj):
    try:
        t = obj.queryText()
    except NotImplementedError:
        return None
    return t.getText(0, -1)


def line(obj, depth):
    states = sorted(pyatspi.stateToString(s) for s in obj.getState().getStates())
    out = "%s%s %r [%s]" % ("  " * depth, obj.getRoleName(), obj.name, " ".join(states))
    text = text_of(obj)
    if text is not None:
        out += " text=%r" % text
    return out


def find(role, prefix):
    for obj, _ in walk_all():
        if obj.getRoleName() == role and obj.name.startswith(prefix):
            return obj
    sys.exit("a11y-client: no %s named %r..." % (role, prefix))


def focused():
    for obj, _ in walk_all():
        if obj.getState().contains(pyatspi.STATE_FOCUSED):
            return "%s %r" % (obj.getRoleName(), obj.name)
    sys.exit("a11y-client: no object has the focus")


def listen(path):
    out = open(path, "w", buffering=1)

    def on_event(e):
        try:
            app = e.source.getApplication()
        except Exception:
            return
        if app is None or app.name != "moseygui":
            return
        out.write("%s %d %d %r\n" % (e.type, e.detail1, e.detail2, e.any_data))

    pyatspi.Registry.registerEventListener(
        on_event, "object:text-changed", "object:text-caret-moved")
    out.write("listening\n")
    pyatspi.Registry.start()


def main(args):
    if args[:1] == ["tree"]:
        for obj, depth in walk_all():
            print(line(obj, depth))
    elif len(args) == 3 and args[0] == "press":
        print(find(args[1], args[2]).queryAction().doAction(0))
    elif len(args) == 3 and args[0] == "text":
        print(text_of(find(args[1], args[2])))
    elif len(args) == 3 and args[0] == "describe":
        print(find(args[1], args[2]).description)
    elif len(args) == 3 and args[0] == "caret":
        print(find(args[1], args[2]).queryText().caretOffset)
    elif len(args) == 3 and args[0] == "before-caret":
        t = find(args[1], args[2]).queryText()
        off = t.caretOffset
        text = t.getText(0, -1)
        print(text[text.rfind("\n", 0, off) + 1:off])
    elif len(args) == 4 and args[0] == "rows":
        obj = find(args[1], args[2])
        off = text_of(obj).find(args[3])
        if off < 0:
            sys.exit("a11y-client: no %r in the text" % args[3])
        for _ in range(2):
            r = Atspi.Text.get_string_at_offset(obj, off, Atspi.TextGranularity.LINE)
            print("%d %d %r" % (r.start_offset, r.end_offset, r.content))
            off = r.end_offset
    elif args == ["focused"]:
        print(focused())
    elif len(args) == 2 and args[0] == "listen":
        listen(args[1])
    else:
        sys.exit(__doc__)


main(sys.argv[1:])
