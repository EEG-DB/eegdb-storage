using Eegdb.Storage;

var directory = Path.Combine(Path.GetTempPath(), "eegdb-storage-smoke-" + Guid.NewGuid());
try
{
    using (var storage = new Storage(directory))
    {
        storage.CreateStudyJson("""
            {"study_id":"csharp-smoke","name":"C# smoke test","channels":[{"channel_id":0,"label":"C3","sample_rate":256,"data_type":1},{"channel_id":1,"label":"F3","sample_rate":256,"data_type":3},{"channel_id":2,"label":"P3","sample_rate":256,"data_type":2},{"channel_id":3,"label":"O3","sample_rate":256,"data_type":4},{"channel_id":4,"label":"T3","sample_rate":256,"data_type":5}]}
            """);
        storage.WriteInt16("csharp-smoke", 0, 0, [1, -2, 3, -4]);
        storage.WriteFloat32("csharp-smoke", 1, 0, [1.5f, -2.25f, 3.75f]);
        storage.WriteInt24("csharp-smoke", 2, 0, [-8388608, 0, 8388607]);
        storage.WriteFloat64("csharp-smoke", 3, 0, [1.125, -2.5, 3.75]);
        storage.WriteInt64("csharp-smoke", 4, 0, [-(1L << 40), 0, 1L << 40]);
        storage.AppendEventsJson("csharp-smoke", """
            [{"type":"marker","onset_us":100,"channel_id":65535,"code":"stim-A"}]
            """);
        storage.Flush("csharp-smoke");
    }
    using (var storage = new Storage(directory))
    {
        if (!storage.ReadInt16("csharp-smoke", 0, 0, 4).SequenceEqual(new short[] { 1, -2, 3, -4 }))
            throw new Exception("C# roundtrip mismatch");
        if (!storage.ReadFloat32("csharp-smoke", 1, 0, 3).SequenceEqual(new float[] { 1.5f, -2.25f, 3.75f }))
            throw new Exception("C# float32 roundtrip mismatch");
        if (!storage.ReadInt24("csharp-smoke", 2, 0, 3).SequenceEqual(new int[] { -8388608, 0, 8388607 }))
            throw new Exception("C# int24 roundtrip mismatch");
        if (!storage.ReadFloat64("csharp-smoke", 3, 0, 3).SequenceEqual(new double[] { 1.125, -2.5, 3.75 }))
            throw new Exception("C# float64 roundtrip mismatch");
        if (!storage.ReadInt64("csharp-smoke", 4, 0, 3).SequenceEqual(new long[] { -(1L << 40), 0, 1L << 40 }))
            throw new Exception("C# int64 roundtrip mismatch");
        if (!storage.ListStudiesJson().Contains("csharp-smoke") || !storage.GetStudyJson("csharp-smoke").Contains("C# smoke test"))
            throw new Exception("C# metadata roundtrip mismatch");
        if (!storage.QueryEventsJson("csharp-smoke", """{"CodePrefix":"stim-"}""").Contains("stim-A"))
            throw new Exception("C# event roundtrip mismatch");
    }
    var segmentPath = Directory.GetFiles(directory, "*.edb", SearchOption.AllDirectories).Single();
    using (var segment = new EDBFile(segmentPath))
    {
        if (!segment.ChannelsJson().Contains("C3"))
            throw new Exception("C# EDB channel metadata mismatch");
        if (!segment.ReadInt16(0, 0, 4).SequenceEqual(new short[] { 1, -2, 3, -4 }))
            throw new Exception("C# EDB sample read mismatch");
        if (!segment.ReadFloat32(1, 0, 3).SequenceEqual(new float[] { 1.5f, -2.25f, 3.75f }) ||
            !segment.ReadInt24(2, 0, 3).SequenceEqual(new int[] { -8388608, 0, 8388607 }) ||
            !segment.ReadFloat64(3, 0, 3).SequenceEqual(new double[] { 1.125, -2.5, 3.75 }) ||
            !segment.ReadInt64(4, 0, 3).SequenceEqual(new long[] { -(1L << 40), 0, 1L << 40 }))
            throw new Exception("C# EDB typed sample read mismatch");
    }
    Console.WriteLine("C# storage roundtrip OK");
}
finally
{
    if (Directory.Exists(directory)) Directory.Delete(directory, recursive: true);
}
