"""Create the shared C and .NET --fixture directory using Python Storage."""

from pathlib import Path
import sys

from eegdb_storage import Storage


def create(path):
    path.mkdir()
    with Storage(path) as store:
        store.create_study(dict(study_id="shared", channels=[
            dict(channel_id=0, label="A", sample_rate=256, data_type=1)]))
        store.write_int16("shared", 0, 4294967300, [0, -2])
        store.write_int16("shared", 0, 4294967303, [7])
        store.research("link", study_id="shared", issuer="test", identifier="1")
        data = store.research("freeze", name="fixture", version="v1",
                              members=[dict(study_id="shared", split="test")])
        windows = [dict(study_id="shared", channels=[0], idx_start=4294967300, idx_end=4294967304)]
        live = store.read_windows(windows)
        assert live[0]["channels"][0]["samples"] == [0, -2, 7]
        assert live == store.read_windows(windows, data["snapshot_id"])


if __name__ == "__main__":
    create(Path(sys.argv[1]))
