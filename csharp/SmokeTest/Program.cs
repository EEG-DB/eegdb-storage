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
        storage.Flush("csharp-smoke");
    }
    using (var storage = new Storage(directory))
    {
        if (!storage.ReadInt16("csharp-smoke", 0, 0, 4).SequenceEqual(new short[] { 1, -2, 3, -4 }))
            throw new Exception("C# roundtrip mismatch");
    }
    Console.WriteLine("C# storage roundtrip OK");
}
finally
{
    if (Directory.Exists(directory)) Directory.Delete(directory, recursive: true);
}
