"""A screen reader's view of moseygui, for scripts/gui-a11y.sh.

It reads moseygui's objects on the accessibility bus through pyatspi,
which is libatspi, the library that Orca uses
(docs/spec/accessibility.md §7). A test tool only.

usage: python3 -I a11y-client.py tree
       python3 -I a11y-client.py press ROLE NAME-PREFIX
       python3 -I a11y-client.py text ROLE NAME-PREFIX
       python3 -I a11y-client.py describe ROLE NAME-PREFIX

  tree   prints each object of each application moseygui, one a line:
         the depth as spaces, the role, the name in quotes, the states,
         and the text, if it has a Text interface.
  press  does the first action of the first object with the role and a
         name that starts with NAME-PREFIX. It prints the result.
  text   prints the text of that object.
  describe
         prints the description of that object.

It ends with 1 when moseygui or the object is not there.
"""

import sys

import pyatspi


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
    else:
        sys.exit(__doc__)


main(sys.argv[1:])
