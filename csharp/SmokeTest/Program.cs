using Eegdb.Storage;

var directory = Path.Combine(Path.GetTempPath(), "eegdb-storage-smoke-" + Guid.NewGuid());
try
{
    using (var storage = new Storage(directory))
    {
        storage.CreateStudyJson("""
            {"study_id":"csharp-smoke","name":"C# smoke test","channels":[{"channel_id":0,"label":"C3","sample_rate":256,"data_type":1}]}
            """);
        storage.WriteInt16("csharp-smoke", 0, 0, [1, -2, 3, -4]);
        storage.AppendEventsJson("csharp-smoke", """
            [{"type":"marker","onset_us":100,"channel_id":65535,"code":"stim-A"}]
            """);
        storage.Flush("csharp-smoke");
    }
    using (var storage = new Storage(directory))
    {
        if (!storage.ReadInt16("csharp-smoke", 0, 0, 4).SequenceEqual(new short[] { 1, -2, 3, -4 }))
            throw new Exception("C# roundtrip mismatch");
        if (!storage.ListStudiesJson().Contains("csharp-smoke") || !storage.GetStudyJson("csharp-smoke").Contains("C# smoke test"))
            throw new Exception("C# metadata roundtrip mismatch");
        if (!storage.QueryEventsJson("csharp-smoke", """{"CodePrefix":"stim-"}""").Contains("stim-A"))
            throw new Exception("C# event roundtrip mismatch");
    }
    Console.WriteLine("C# storage roundtrip OK");
}
finally
{
    if (Directory.Exists(directory)) Directory.Delete(directory, recursive: true);
}
