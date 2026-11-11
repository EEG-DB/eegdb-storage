using Eegdb.Storage;
using System.Reflection;
using System.Text.Json.Nodes;

static void AssertPublicApiSurface()
{
    var expectedStorage = new HashSet<string>
    {
        "CreateStudyJson", "ImportEDFJson", "ResumeEDFImportJson", "ListEDFImportJobsJson",
        "CancelEDFImport", "ExportEDFJson", "ExportEDFAsync", "UpdateStudyJson", "DeleteStudy",
        "GetStudyJson", "ListStudiesJson", "AppendEventsJson", "QueryEventsJson",
        "QueryStudySignalSnapshotJson", "QueryStudySignalSnapshotAsync", "ScanQualityJson",
        "ScanQualityAsync", "QueryQualityAnnotationsJson", "QueryQualityOverviewJson",
        "QualityScoreJson", "AddQualityAnnotationJson", "UpdateQualityAnnotationJson",
        "DeleteQualityAnnotation", "QualitySummariesJson", "WriteInt16", "WriteFloat32",
        "WriteInt24", "WriteFloat64", "WriteInt64", "ReadInt16", "ReadFloat32", "ReadInt24",
        "ReadFloat64", "ReadInt64", "Flush", "CheckIntegrityJson", "CheckIntegrityAsync",
        "WriteInt16Chunks", "WriteInt24Chunks", "WriteFloat32Chunks", "WriteFloat64Chunks",
        "WriteInt64Chunks", "ReadInt16Chunks", "ReadInt24Chunks", "ReadFloat32Chunks",
        "ReadFloat64Chunks", "ReadInt64Chunks", "Dispose"
    };
    var expectedEDB = new HashSet<string>
    {
        "ChannelsJson", "ReadInt16", "ReadInt24", "ReadFloat32", "ReadFloat64", "ReadInt64", "Dispose"
    };
    static HashSet<string> PublicMethods(Type type) => type
        .GetMethods(BindingFlags.Public | BindingFlags.Instance | BindingFlags.DeclaredOnly)
        .Where(method => !method.IsSpecialName).Select(method => method.Name).ToHashSet();
    if (!PublicMethods(typeof(Storage)).SetEquals(expectedStorage))
        throw new Exception("C# Storage public API coverage list is stale");
    if (!PublicMethods(typeof(EDBFile)).SetEquals(expectedEDB))
        throw new Exception("C# EDBFile public API coverage list is stale");
}

AssertPublicApiSurface();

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
        if (storage.WriteInt16Chunks("csharp-smoke", 0, 4, [5, 6], 1) != 2 ||
            storage.WriteFloat32Chunks("csharp-smoke", 1, 3, [4.5f, 5.5f], 1) != 2 ||
            storage.WriteInt24Chunks("csharp-smoke", 2, 3, [10, 11], 1) != 2 ||
            storage.WriteFloat64Chunks("csharp-smoke", 3, 3, [4.25, 5.25], 1) != 2 ||
            storage.WriteInt64Chunks("csharp-smoke", 4, 3, [12L, 13L], 1) != 2)
            throw new Exception("C# chunk write count mismatch");
        storage.AppendEventsJson("csharp-smoke", """
            [{"type":"marker","onset_us":100,"channel_id":65535,"code":"stim-A"}]
            """);
        storage.Flush("csharp-smoke");
    }
    using (var storage = new Storage(directory))
    {
        if (!storage.ReadInt16("csharp-smoke", 0, 0, 6).SequenceEqual(new short[] { 1, -2, 3, -4, 5, 6 }))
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
        if (!storage.ReadInt16Chunks("csharp-smoke", 0, 0, 6, 2).SelectMany(x => x).SequenceEqual(new short[] { 1, -2, 3, -4, 5, 6 }))
            throw new Exception("C# int16 chunk read mismatch");
        if (!storage.ReadFloat32Chunks("csharp-smoke", 1, 0, 5, 2).SelectMany(x => x).SequenceEqual(new float[] { 1.5f, -2.25f, 3.75f, 4.5f, 5.5f }))
            throw new Exception("C# float32 chunk read mismatch");
        if (!storage.ReadInt24Chunks("csharp-smoke", 2, 0, 5, 2).SelectMany(x => x).SequenceEqual(new int[] { -8388608, 0, 8388607, 10, 11 }))
            throw new Exception("C# int24 chunk read mismatch");
        if (!storage.ReadFloat64Chunks("csharp-smoke", 3, 0, 5, 2).SelectMany(x => x).SequenceEqual(new double[] { 1.125, -2.5, 3.75, 4.25, 5.25 }))
            throw new Exception("C# float64 chunk read mismatch");
        var int64Chunks = storage.ReadInt64Chunks("csharp-smoke", 4, 0, 5, 2).SelectMany(x => x).ToArray();
        if (!int64Chunks.SequenceEqual(new long[] { -(1L << 40), 0, 1L << 40, 12, 13 }))
            throw new Exception($"C# int64 chunk read mismatch: {string.Join(',', int64Chunks)}");

        var study = JsonNode.Parse(storage.GetStudyJson("csharp-smoke"))!.AsObject();
        study["name"] = "C# updated smoke test";
        storage.UpdateStudyJson(study.ToJsonString());
        if (!storage.GetStudyJson("csharp-smoke").Contains("updated"))
            throw new Exception("C# update mismatch");
        if (!storage.QueryStudySignalSnapshotJson("csharp-smoke", 0, 3).Contains("channels") ||
            !storage.QueryStudySignalSnapshotAsync("csharp-smoke", 0, 3).GetAwaiter().GetResult().Contains("channels"))
            throw new Exception("C# snapshot mismatch");
        var annotation = JsonNode.Parse(storage.AddQualityAnnotationJson("""
            {"study_id":"csharp-smoke","channel_id":0,"start_index":1,"end_index":3,"type":"flatline","severity":"bad","confidence":1,"source":"manual"}
            """))!.AsObject();
        annotation["severity"] = "warning";
        annotation = JsonNode.Parse(storage.UpdateQualityAnnotationJson(annotation.ToJsonString()))!.AsObject();
        const string qualityFilter = """{"study_id":"csharp-smoke"}""";
        if (!storage.QueryQualityAnnotationsJson(qualityFilter).Contains("flatline") ||
            !storage.QueryQualityOverviewJson(qualityFilter).Contains("summaries") ||
            !storage.QualitySummariesJson("csharp-smoke").Contains("csharp-smoke") ||
            !storage.QualityScoreJson(qualityFilter).Contains("score") ||
            !storage.ScanQualityJson("csharp-smoke").Contains("scanned_channels") ||
            !storage.ScanQualityAsync("csharp-smoke").GetAwaiter().GetResult().Contains("scanned_channels") ||
            !storage.CheckIntegrityJson().Contains("\"ok\":true") ||
            !storage.CheckIntegrityAsync().GetAwaiter().GetResult().Contains("\"ok\":true"))
            throw new Exception("C# quality or integrity API mismatch");
        storage.DeleteQualityAnnotation("csharp-smoke", annotation["id"]!.GetValue<long>());
        if (storage.ListEDFImportJobsJson() != "[]")
            throw new Exception("C# import job list should be empty");
        try { storage.ResumeEDFImportJson("missing-job"); throw new Exception("resume should fail"); }
        catch (InvalidOperationException) { }
        try { storage.CancelEDFImport("missing-job"); throw new Exception("cancel should fail"); }
        catch (InvalidOperationException) { }
    }

    var edbPath = Directory.GetFiles(Path.Combine(directory, "sstables"), "*.edb").Single();
    using (var edb = new EDBFile(edbPath))
    {
        if (!edb.ChannelsJson().Contains("C3") ||
            !edb.ReadInt16(0, 0, 6).SequenceEqual(new short[] { 1, -2, 3, -4, 5, 6 }) ||
            !edb.ReadFloat32(1, 0, 5).SequenceEqual(new float[] { 1.5f, -2.25f, 3.75f, 4.5f, 5.5f }) ||
            !edb.ReadInt24(2, 0, 5).SequenceEqual(new int[] { -8388608, 0, 8388607, 10, 11 }) ||
            !edb.ReadFloat64(3, 0, 5).SequenceEqual(new double[] { 1.125, -2.5, 3.75, 4.25, 5.25 }) ||
            !edb.ReadInt64(4, 0, 5).SequenceEqual(new long[] { -(1L << 40), 0, 1L << 40, 12, 13 }))
            throw new Exception("C# EDBFile mismatch");
    }

    using (var storage = new Storage(directory))
    {
        storage.DeleteStudy("csharp-smoke");
        if (storage.ListStudiesJson() != "[]") throw new Exception("C# delete mismatch");
    }

    var realEDF = Environment.GetEnvironmentVariable("EEGDB_REAL_EDF");
    if (!string.IsNullOrWhiteSpace(realEDF))
    {
        var realDirectory = Path.Combine(Path.GetTempPath(), "eegdb-csharp-real-" + Guid.NewGuid());
        try
        {
            using var storage = new Storage(realDirectory);
            var imported = JsonNode.Parse(storage.ImportEDFJson(realEDF, """{"binding":"csharp"}"""))!.AsObject();
            var importedStudy = imported["study"]!.AsObject();
            var studyId = importedStudy["study_id"]!.GetValue<string>();
            var exportPath = Path.Combine(realDirectory, "roundtrip.bdf");
            var directExportPath = Path.Combine(realDirectory, "roundtrip-direct.bdf");
            var statuses = new List<ExportProgress>();
            storage.ExportEDFAsync(studyId, exportPath, progress: new Progress<ExportProgress>(statuses.Add)).GetAwaiter().GetResult();
            storage.ExportEDFJson(studyId, directExportPath);
            if (!File.Exists(exportPath) || !File.Exists(directExportPath) || storage.ReadInt24(studyId, 0, 0, 32).Length != 32)
                throw new Exception("C# real EDF workflow mismatch");
        }
        finally { if (Directory.Exists(realDirectory)) Directory.Delete(realDirectory, recursive: true); }
    }
    Console.WriteLine("C# storage roundtrip OK");
}
finally
{
    if (Directory.Exists(directory)) Directory.Delete(directory, recursive: true);
}
