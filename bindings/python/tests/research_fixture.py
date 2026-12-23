"""Create the shared C and .NET --fixture directory using Python Storage."""

from pathlib import Path
import sys
import threading

from eegdb_storage import Storage, StorageError


def create(path):
    path.mkdir()
    windows = [dict(study_id="shared", channels=[0], idx_start=4294967300, idx_end=4294967304)]
    layer = dict(layer_id="events", name="Events", scope="channels", modes=["point"],
                 labels=[dict(id="a", name="First"), dict(id="b", name="Second")])
    snapshots = []
    with Storage(path) as store:
        store.create_study(dict(study_id="shared", channels=[
            dict(channel_id=0, label="A", sample_rate=256, data_type=1)]))
        store.write_int16("shared", 0, 4294967300, [0, -2])
        store.write_int16("shared", 0, 4294967303, [7])
        store.research("link", study_id="shared", issuer="test", identifier="1")
        live = store.read_windows(windows)
        assert live[0]["channels"][0]["samples"] == [0, -2, 7]
        for rev, definition in enumerate(layer["labels"], 1):
            label = dict(channel_id=0, start_us=0, end_us=0, time_kind="point",
                         definition_id=definition["id"], label=definition["name"])
            if rev == 1:
                label["confidence"] = 0
                key = store.research("create", study_id="shared", name="marks",
                                     layer=layer, labels=[label])["set_id"]
            else:
                store.research("revise", study_id="shared", set_id=key, base_revision=1, labels=[label])
            store.research("publish", study_id="shared", set_id=key, revision=rev)
            data = store.research("freeze", name="fixture", version=f"v{rev}", members=[
                dict(study_id="shared", split="test", set_id=key, revision=rev)])
            snapshots.append(data)
        store.delete_study("shared")
    with Storage(path) as store:
        cancelled = threading.Event()
        cancelled.set()
        try:
            store.check_integrity(cancel_event=cancelled)
        except InterruptedError:
            pass
        else:
            raise AssertionError("integrity check did not cancel")
        assert store.check_integrity()["ok"]
        for data in snapshots:
            sid = data["snapshot_id"]
            assert data == store.research("manifest", snapshot_id=sid)
            assert live == store.read_windows(windows, sid)
            packed = store.read_windows(windows, sid, packed=True)
            assert packed[0]["channels"][0]["samples_le"] == bytes([0, 0, 254, 255, 7, 0])
        for sid, limit, code in [("", 0, -3), (snapshots[0]["snapshot_id"], 3, -5)]:
            try:
                store.read_windows(windows, sid, limit=limit)
            except StorageError as exc:
                assert exc.code == code
            else:
                raise AssertionError(f"expected Storage error {code}")


if __name__ == "__main__":
    create(Path(sys.argv[1]))
