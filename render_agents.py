"""Render the two LaunchAgent templates without loading or replacing any job."""
import plistlib
import sys
from pathlib import Path


def render(dest):
    dest.mkdir(parents=True, exist_ok=True)
    for path in sorted(Path(__file__).with_name("launchd").glob("*.plist.in")):
        agent = plistlib.loads(path.read_bytes())
        home = str(Path.home())
        for key in ("StandardErrorPath", "StandardOutPath"):
            agent[key] = agent[key].replace("__HOME__", home)
        args = agent["ProgramArguments"]
        if args[0] == "/bin/zsh":
            args[-1] = args[-1].replace("__HOME__/", '"$HOME"/')
        else:
            agent["ProgramArguments"] = [a.replace("__HOME__", home) for a in args]
        target = dest / (agent["Label"] + ".plist")
        with target.open("xb") as out:
            plistlib.dump(agent, out)
        print(target)


if __name__ == "__main__":
    render(Path(sys.argv[1]) if len(sys.argv) > 1 else Path.home() / "Library/LaunchAgents")
