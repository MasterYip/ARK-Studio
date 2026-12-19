"""Python tests (the legacy suite of the frozen Python server and the contract tools)."""
import atexit
import os
import shutil
import sys
import tempfile
from pathlib import Path

# The frozen Python server lives in ark_studio/python/ (import name arkstudio):
# importable here and in child processes (python -m arkstudio).
_ARK_PY = str(Path(__file__).resolve().parents[2] / "ark_studio" / "python")
if _ARK_PY not in sys.path:
    sys.path.insert(0, _ARK_PY)
if _ARK_PY not in os.environ.get("PYTHONPATH", "").split(os.pathsep):
    os.environ["PYTHONPATH"] = os.pathsep.join(p for p in (_ARK_PY, os.environ.get("PYTHONPATH", "")) if p)


def _isolate_org_db() -> None:
    """Keep Python tests away from a host ``ARK_ORG_DB`` (T-0825).

    ``App()`` resolves its organization database through
    ``arkstudio.org.default_org_path()``, which honors ``ARK_ORG_DB``. A shell
    that exports a live database path would otherwise make every test write
    into that file. Redirect the variable to a throwaway directory for child
    processes, and make in-process default paths derive from the test's
    temporary project root (the behavior when the variable is unset). The
    original value is restored and the directory removed at interpreter exit.
    """
    if getattr(sys, "_ark_python_tests_org_db_isolated", False):
        return
    try:
        # Absent in the public export, which drops the frozen Python server.
        from arkstudio import org as _org
    except ImportError:
        _org = None

    previous = os.environ.get("ARK_ORG_DB")
    temp_dir = Path(tempfile.mkdtemp(prefix="ark-python-test-org-"))
    os.environ["ARK_ORG_DB"] = str(temp_dir / "org.sqlite3")
    original_default_org_path = _org.default_org_path if _org is not None else None

    def _test_default_org_path(project_root: str | Path) -> Path:
        # Deliberately ignore ARK_ORG_DB (host-inherited or set by a test):
        # tests keep the organization database beside their temporary projects.
        return (Path(project_root).resolve().parent / "org.sqlite3")

    if _org is not None:
        _org.default_org_path = _test_default_org_path

    def _restore() -> None:
        if _org is not None:
            _org.default_org_path = original_default_org_path
        if previous is None:
            os.environ.pop("ARK_ORG_DB", None)
        else:
            os.environ["ARK_ORG_DB"] = previous
        shutil.rmtree(temp_dir, ignore_errors=True)

    atexit.register(_restore)
    sys._ark_python_tests_org_db_isolated = True


_isolate_org_db()
