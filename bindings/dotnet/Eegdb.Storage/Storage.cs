using System.Runtime.InteropServices;
using System.Text.Json;

namespace Eegdb.Storage;

public sealed record ExportProgress(ulong JobId, string Stage, ulong Completed, ulong Total,
    bool Done, bool CancelRequested, string? Error);

public sealed class Storage : IDisposable
{
    private ulong handle;
    private bool disposed;

    public Storage(string path)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(path);
        Check(Native.Open(path, out handle, out var error), error);
    }

    public void CreateStudyJson(string json)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(json);
        Check(Native.CreateStudyJson(Handle, json, out var error), error);
    }

    public string ImportEDFJson(string path, string attributesJson = "{}")
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(path);
        ArgumentException.ThrowIfNullOrWhiteSpace(attributesJson);
        var status = Native.ImportEDF(Handle, path, attributesJson, out var result, out var error);
        if (status < 0) Check(status, error);
        if (status is not (0 or 1)) throw new InvalidOperationException($"Unexpected import status: {status}.");
        return DecodeJson(result);
    }

    public string ResumeEDFImportJson(string resumeJobId)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(resumeJobId);
        Check(Native.ResumeEDFImport(Handle, resumeJobId, out var result, out var error), error);
        return DecodeJson(result);
    }

    public string ListEDFImportJobsJson()
    {
        Check(Native.ListEDFImportJobs(Handle, out var result, out var error), error);
        return DecodeJson(result);
    }

    public void CancelEDFImport(string resumeJobId)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(resumeJobId);
        Check(Native.CancelEDFImport(Handle, resumeJobId, out var error), error);
    }

    /// <summary>Exports EDF/BDF in the Study's source format using bounded-memory streaming.</summary>
    public string ExportEDFJson(string studyId, string outputPath)
        => ExportEDFAsync(studyId, outputPath).GetAwaiter().GetResult();

    public async Task<string> ExportEDFAsync(string studyId, string outputPath,
        CancellationToken cancellationToken = default, int pollIntervalMilliseconds = 50,
        IProgress<ExportProgress>? progress = null)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentException.ThrowIfNullOrWhiteSpace(outputPath);
        if (pollIntervalMilliseconds <= 0) throw new ArgumentOutOfRangeException(nameof(pollIntervalMilliseconds));
        Check(Native.ExportEDFStart(Handle, studyId, outputPath, out var exportId, out var error), error);
        ExportProgress? lastProgress = null;
        try
        {
            while (true)
            {
                cancellationToken.ThrowIfCancellationRequested();
                if (progress is not null)
                {
                    Check(Native.ExportEDFStatus(Handle, exportId, out var statusJson, out error), error);
                    var json = DecodeJson(statusJson);
                    var progressStatus = JsonSerializer.Deserialize<ExportProgress>(json,
                        new JsonSerializerOptions { PropertyNameCaseInsensitive = true });
                    if (progressStatus is not null && progressStatus != lastProgress)
                    {
                        progress.Report(progressStatus);
                        lastProgress = progressStatus;
                    }
                }
                var status = Native.ExportEDFPoll(Handle, exportId, out var result, out var done, out error);
                if (status != 0) Check(status, error);
                if (done != 0) return DecodeJson(result);
                await Task.Delay(pollIntervalMilliseconds, cancellationToken).ConfigureAwait(false);
            }
        }
        catch
        {
            await CancelExportAndWait(exportId).ConfigureAwait(false);
            throw;
        }
    }

    private async Task CancelExportAndWait(ulong exportId)
    {
        try
        {
            Check(Native.CancelEDFExport(Handle, exportId, out var error), error);
            while (true)
            {
                var status = Native.ExportEDFPoll(Handle, exportId, out var result, out var done, out error);
                if (result != IntPtr.Zero) Native.Free(result);
                if (status != 0)
                {
                    try { Check(status, error); }
                    catch { return; }
                }
                if (done != 0) return;
                await Task.Delay(10).ConfigureAwait(false);
            }
        }
        catch { }
    }

    public void UpdateStudyJson(string json)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(json);
        Check(Native.UpdateStudyJson(Handle, json, out var error), error);
    }

    public void DeleteStudy(string studyId)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        Check(Native.DeleteStudy(Handle, studyId, out var error), error);
    }

    public string GetStudyJson(string studyId)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        Check(Native.GetStudyJson(Handle, studyId, out var result, out var error), error);
        return DecodeJson(result);
    }

    public string ListStudiesJson()
    {
        Check(Native.ListStudiesJson(Handle, out var result, out var error), error);
        return DecodeJson(result);
    }

    public void AppendEventsJson(string studyId, string eventsJson)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentException.ThrowIfNullOrWhiteSpace(eventsJson);
        Check(Native.AppendEventsJson(Handle, studyId, eventsJson, out var error), error);
    }

    public string QueryEventsJson(string studyId, string filterJson = "{}")
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentException.ThrowIfNullOrWhiteSpace(filterJson);
        Check(Native.QueryEventsJson(Handle, studyId, filterJson, out var result, out var error), error);
        return DecodeJson(result);
    }

    /// <summary>Reads a stable, sparse-aware snapshot across every Study channel.</summary>
    public string QueryStudySignalSnapshotJson(string studyId, ulong startIndex, ulong endIndex)
        => QueryStudySignalSnapshotAsync(studyId, startIndex, endIndex).GetAwaiter().GetResult();

    public async Task<string> QueryStudySignalSnapshotAsync(string studyId, ulong startIndex, ulong endIndex,
        CancellationToken cancellationToken = default, int pollIntervalMilliseconds = 50)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        if (endIndex < startIndex) throw new ArgumentOutOfRangeException(nameof(endIndex));
        if (pollIntervalMilliseconds <= 0) throw new ArgumentOutOfRangeException(nameof(pollIntervalMilliseconds));
        Check(Native.QueryStudySignalSnapshotStart(Handle, studyId, startIndex, endIndex, out var jobId, out var error), error);
        try
        {
            while (true)
            {
                cancellationToken.ThrowIfCancellationRequested();
                var status = Native.QueryStudySignalSnapshotPoll(Handle, jobId, out var result, out var done, out error);
                if (status != 0) Check(status, error);
                if (done != 0) return DecodeJson(result);
                await Task.Delay(pollIntervalMilliseconds, cancellationToken).ConfigureAwait(false);
            }
        }
        catch
        {
            await CancelSignalSnapshotAndWait(jobId).ConfigureAwait(false);
            throw;
        }
    }

    private async Task CancelSignalSnapshotAndWait(ulong jobId)
    {
        try
        {
            Check(Native.CancelSignalSnapshot(Handle, jobId, out var error), error);
            while (true)
            {
                var status = Native.QueryStudySignalSnapshotPoll(Handle, jobId, out var result, out var done, out error);
                if (result != IntPtr.Zero) Native.Free(result);
                if (status != 0)
                {
                    try { Check(status, error); }
                    catch { return; }
                }
                if (done != 0) return;
                await Task.Delay(10).ConfigureAwait(false);
            }
        }
        catch { }
    }

    public string ScanQualityJson(string studyId, string optionsJson = "{}")
        => ScanQualityAsync(studyId, optionsJson).GetAwaiter().GetResult();

    public async Task<string> ScanQualityAsync(string studyId, string optionsJson = "{}",
        CancellationToken cancellationToken = default, int pollIntervalMilliseconds = 50)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentException.ThrowIfNullOrWhiteSpace(optionsJson);
        if (pollIntervalMilliseconds <= 0) throw new ArgumentOutOfRangeException(nameof(pollIntervalMilliseconds));
        Check(Native.ScanQualityStart(Handle, studyId, optionsJson, out var jobId, out var error), error);
        try
        {
            while (true)
            {
                cancellationToken.ThrowIfCancellationRequested();
                var status = Native.ScanQualityPoll(Handle, jobId, out var result, out var done, out error);
                if (status != 0) Check(status, error);
                if (done != 0) return DecodeJson(result);
                await Task.Delay(pollIntervalMilliseconds, cancellationToken).ConfigureAwait(false);
            }
        }
        catch
        {
            await CancelQualityScanAndWait(jobId).ConfigureAwait(false);
            throw;
        }
    }

    private async Task CancelQualityScanAndWait(ulong jobId)
    {
        try
        {
            Check(Native.CancelQualityScan(Handle, jobId, out var error), error);
            while (true)
            {
                var status = Native.ScanQualityPoll(Handle, jobId, out var result, out var done, out error);
                if (result != IntPtr.Zero) Native.Free(result);
                if (status != 0)
                {
                    try { Check(status, error); }
                    catch { return; }
                }
                if (done != 0) return;
                await Task.Delay(10).ConfigureAwait(false);
            }
        }
        catch { }
    }

    public string QueryQualityAnnotationsJson(string filterJson)
        => QualityJson(Native.QueryQualityAnnotationsJson, filterJson);

    public string QueryQualityOverviewJson(string filterJson)
        => QualityJson(Native.QueryQualityOverviewJson, filterJson);

    public string QualityScoreJson(string filterJson)
        => QualityJson(Native.QualityScoreJson, filterJson);

    public string AddQualityAnnotationJson(string annotationJson)
        => QualityJson(Native.AddQualityAnnotationJson, annotationJson);

    public string UpdateQualityAnnotationJson(string annotationJson)
        => QualityJson(Native.UpdateQualityAnnotationJson, annotationJson);

    public void DeleteQualityAnnotation(string studyId, long annotationId)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        if (annotationId <= 0) throw new ArgumentOutOfRangeException(nameof(annotationId));
        Check(Native.DeleteQualityAnnotation(Handle, studyId, annotationId, out var error), error);
    }

    public string QualitySummariesJson(string studyId)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        Check(Native.QualitySummariesJson(Handle, studyId, out var result, out var error), error);
        return DecodeJson(result);
    }

    private delegate int QualityQuery(ulong handle, string filterJson, out IntPtr result, out IntPtr error);

    private string QualityJson(QualityQuery query, string filterJson)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(filterJson);
        Check(query(Handle, filterJson, out var result, out var error), error);
        return DecodeJson(result);
    }

    public void WriteInt16(string studyId, ushort channelId, ulong startIndex, short[] samples)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentNullException.ThrowIfNull(samples);
        Check(Native.WriteInt16(Handle, studyId, channelId, startIndex, samples, (nuint)samples.Length, out var error), error);
    }

    public void WriteFloat32(string studyId, ushort channelId, ulong startIndex, float[] samples)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentNullException.ThrowIfNull(samples);
        if (samples.Length == 0 || samples.Any(value => !float.IsFinite(value)))
            throw new ArgumentException("Samples must contain finite float32 values.", nameof(samples));
        Check(Native.WriteFloat32(Handle, studyId, channelId, startIndex, samples, (nuint)samples.Length, out var error), error);
    }

    public void WriteInt24(string studyId, ushort channelId, ulong startIndex, int[] samples)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentNullException.ThrowIfNull(samples);
        if (samples.Length == 0 || samples.Any(value => value < -(1 << 23) || value >= 1 << 23))
            throw new ArgumentException("Samples must fit signed int24.", nameof(samples));
        Check(Native.WriteInt24(Handle, studyId, channelId, startIndex, samples, (nuint)samples.Length, out var error), error);
    }

    public void WriteFloat64(string studyId, ushort channelId, ulong startIndex, double[] samples)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentNullException.ThrowIfNull(samples);
        if (samples.Length == 0 || samples.Any(value => !double.IsFinite(value)))
            throw new ArgumentException("Samples must contain finite float64 values.", nameof(samples));
        Check(Native.WriteFloat64(Handle, studyId, channelId, startIndex, samples, (nuint)samples.Length, out var error), error);
    }

    public void WriteInt64(string studyId, ushort channelId, ulong startIndex, long[] samples)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentNullException.ThrowIfNull(samples);
        if (samples.Length == 0) throw new ArgumentException("Samples are required.", nameof(samples));
        Check(Native.WriteInt64(Handle, studyId, channelId, startIndex, samples, (nuint)samples.Length, out var error), error);
    }

    public short[] ReadInt16(string studyId, ushort channelId, ulong startIndex, ulong endIndex)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        if (endIndex < startIndex) throw new ArgumentOutOfRangeException(nameof(endIndex));
        Check(Native.ReadInt16(Handle, studyId, channelId, startIndex, endIndex, out var buffer, out var count, out var error), error);
        try
        {
            if (count > int.MaxValue) throw new InvalidOperationException("Read result exceeds .NET array size.");
            var result = new short[(int)count];
            if (result.Length != 0) Marshal.Copy(buffer, result, 0, result.Length);
            return result;
        }
        finally
        {
            if (buffer != IntPtr.Zero) Native.Free(buffer);
        }
    }

    public float[] ReadFloat32(string studyId, ushort channelId, ulong startIndex, ulong endIndex)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        if (endIndex < startIndex) throw new ArgumentOutOfRangeException(nameof(endIndex));
        Check(Native.ReadFloat32(Handle, studyId, channelId, startIndex, endIndex, out var buffer, out var count, out var error), error);
        try
        {
            if (count > int.MaxValue) throw new InvalidOperationException("Read result exceeds .NET array size.");
            var result = new float[(int)count];
            if (result.Length != 0) Marshal.Copy(buffer, result, 0, result.Length);
            return result;
        }
        finally
        {
            if (buffer != IntPtr.Zero) Native.Free(buffer);
        }
    }

    public int[] ReadInt24(string studyId, ushort channelId, ulong startIndex, ulong endIndex)
    {
        CheckRange(studyId, startIndex, endIndex);
        Check(Native.ReadInt24(Handle, studyId, channelId, startIndex, endIndex, out var buffer, out var count, out var error), error);
        try
        {
            var result = new int[ArrayCount(count)];
            if (result.Length != 0) Marshal.Copy(buffer, result, 0, result.Length);
            return result;
        }
        finally { if (buffer != IntPtr.Zero) Native.Free(buffer); }
    }

    public double[] ReadFloat64(string studyId, ushort channelId, ulong startIndex, ulong endIndex)
    {
        CheckRange(studyId, startIndex, endIndex);
        Check(Native.ReadFloat64(Handle, studyId, channelId, startIndex, endIndex, out var buffer, out var count, out var error), error);
        try
        {
            var result = new double[ArrayCount(count)];
            if (result.Length != 0) Marshal.Copy(buffer, result, 0, result.Length);
            return result;
        }
        finally { if (buffer != IntPtr.Zero) Native.Free(buffer); }
    }

    public long[] ReadInt64(string studyId, ushort channelId, ulong startIndex, ulong endIndex)
    {
        CheckRange(studyId, startIndex, endIndex);
        Check(Native.ReadInt64(Handle, studyId, channelId, startIndex, endIndex, out var buffer, out var count, out var error), error);
        try
        {
            var result = new long[ArrayCount(count)];
            if (result.Length != 0) Marshal.Copy(buffer, result, 0, result.Length);
            return result;
        }
        finally { if (buffer != IntPtr.Zero) Native.Free(buffer); }
    }

    public void Flush(string studyId)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        Check(Native.Flush(Handle, studyId, out var error), error);
    }

    /// <summary>Returns a read-only integrity report; quick mode skips block reads and checksums.</summary>
    public string CheckIntegrityJson(bool quick = false)
        => CheckIntegrityAsync(quick).GetAwaiter().GetResult();

    public async Task<string> CheckIntegrityAsync(bool quick = false, CancellationToken cancellationToken = default,
        int pollIntervalMilliseconds = 50)
    {
        if (pollIntervalMilliseconds <= 0) throw new ArgumentOutOfRangeException(nameof(pollIntervalMilliseconds));
        Check(Native.CheckIntegrityStart(Handle, quick ? 1 : 0, out var jobId, out var error), error);
        try
        {
            while (true)
            {
                cancellationToken.ThrowIfCancellationRequested();
                var status = Native.CheckIntegrityPoll(Handle, jobId, out var result, out var done, out error);
                if (status != 0) Check(status, error);
                if (done != 0) return DecodeJson(result);
                await Task.Delay(pollIntervalMilliseconds, cancellationToken).ConfigureAwait(false);
            }
        }
        catch
        {
            await CancelIntegrityCheckAndWait(jobId).ConfigureAwait(false);
            throw;
        }
    }

    private async Task CancelIntegrityCheckAndWait(ulong jobId)
    {
        try
        {
            Check(Native.CancelIntegrityCheck(Handle, jobId, out var error), error);
            while (true)
            {
                var status = Native.CheckIntegrityPoll(Handle, jobId, out var result, out var done, out error);
                if (result != IntPtr.Zero) Native.Free(result);
                if (status != 0)
                {
                    try { Check(status, error); }
                    catch { return; }
                }
                if (done != 0) return;
                await Task.Delay(10).ConfigureAwait(false);
            }
        }
        catch { }
    }

    public ulong WriteInt16Chunks(string studyId, ushort channelId, ulong startIndex, IEnumerable<short> samples, int chunkSize = 65536) =>
        WriteChunks(studyId, channelId, startIndex, samples, chunkSize, WriteInt16);
    public ulong WriteInt24Chunks(string studyId, ushort channelId, ulong startIndex, IEnumerable<int> samples, int chunkSize = 65536) =>
        WriteChunks(studyId, channelId, startIndex, samples, chunkSize, WriteInt24);
    public ulong WriteFloat32Chunks(string studyId, ushort channelId, ulong startIndex, IEnumerable<float> samples, int chunkSize = 65536) =>
        WriteChunks(studyId, channelId, startIndex, samples, chunkSize, WriteFloat32);
    public ulong WriteFloat64Chunks(string studyId, ushort channelId, ulong startIndex, IEnumerable<double> samples, int chunkSize = 65536) =>
        WriteChunks(studyId, channelId, startIndex, samples, chunkSize, WriteFloat64);
    public ulong WriteInt64Chunks(string studyId, ushort channelId, ulong startIndex, IEnumerable<long> samples, int chunkSize = 65536) =>
        WriteChunks(studyId, channelId, startIndex, samples, chunkSize, WriteInt64);

    public IEnumerable<short[]> ReadInt16Chunks(string studyId, ushort channelId, ulong startIndex, ulong endIndex, int chunkSize = 65536) =>
        ReadChunks(startIndex, endIndex, chunkSize, (start, end) => ReadInt16(studyId, channelId, start, end));
    public IEnumerable<int[]> ReadInt24Chunks(string studyId, ushort channelId, ulong startIndex, ulong endIndex, int chunkSize = 65536) =>
        ReadChunks(startIndex, endIndex, chunkSize, (start, end) => ReadInt24(studyId, channelId, start, end));
    public IEnumerable<float[]> ReadFloat32Chunks(string studyId, ushort channelId, ulong startIndex, ulong endIndex, int chunkSize = 65536) =>
        ReadChunks(startIndex, endIndex, chunkSize, (start, end) => ReadFloat32(studyId, channelId, start, end));
    public IEnumerable<double[]> ReadFloat64Chunks(string studyId, ushort channelId, ulong startIndex, ulong endIndex, int chunkSize = 65536) =>
        ReadChunks(startIndex, endIndex, chunkSize, (start, end) => ReadFloat64(studyId, channelId, start, end));
    public IEnumerable<long[]> ReadInt64Chunks(string studyId, ushort channelId, ulong startIndex, ulong endIndex, int chunkSize = 65536) =>
        ReadChunks(startIndex, endIndex, chunkSize, (start, end) => ReadInt64(studyId, channelId, start, end));

    private static ulong WriteChunks<T>(string studyId, ushort channelId, ulong startIndex,
        IEnumerable<T> samples, int chunkSize, Action<string, ushort, ulong, T[]> write)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        ArgumentNullException.ThrowIfNull(samples);
        if (chunkSize <= 0) throw new ArgumentOutOfRangeException(nameof(chunkSize));
        var buffer = new List<T>(chunkSize);
        var cursor = startIndex;
        foreach (var sample in samples)
        {
            buffer.Add(sample);
            if (buffer.Count != chunkSize) continue;
            cursor = WriteChunk(studyId, channelId, cursor, buffer, write);
            buffer.Clear();
        }
        if (buffer.Count != 0) cursor = WriteChunk(studyId, channelId, cursor, buffer, write);
        return cursor - startIndex;
    }

    private static ulong WriteChunk<T>(string studyId, ushort channelId, ulong startIndex,
        List<T> buffer, Action<string, ushort, ulong, T[]> write)
    {
        if (startIndex > ulong.MaxValue - (ulong)buffer.Count)
            throw new ArgumentOutOfRangeException(nameof(startIndex), "Sample range exceeds uint64 index space.");
        write(studyId, channelId, startIndex, buffer.ToArray());
        return startIndex + (ulong)buffer.Count;
    }

    private static IEnumerable<T[]> ReadChunks<T>(ulong startIndex, ulong endIndex, int chunkSize,
        Func<ulong, ulong, T[]> read)
    {
        if (endIndex < startIndex) throw new ArgumentOutOfRangeException(nameof(endIndex));
        if (chunkSize <= 0) throw new ArgumentOutOfRangeException(nameof(chunkSize));
        var cursor = startIndex;
        var step = (ulong)chunkSize;
        while (cursor < endIndex)
        {
            var remaining = endIndex - cursor;
            var next = remaining <= step ? endIndex : cursor + step;
            yield return read(cursor, next);
            cursor = next;
        }
    }

    public void Dispose()
    {
        if (disposed) return;
        disposed = true;
        if (handle == 0) return;
        var oldHandle = handle;
        handle = 0;
        Check(Native.Close(oldHandle, out var error), error);
    }

    private ulong Handle => !disposed && handle != 0 ? handle : throw new ObjectDisposedException(nameof(Storage));

    private static void CheckRange(string studyId, ulong startIndex, ulong endIndex)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(studyId);
        if (endIndex < startIndex) throw new ArgumentOutOfRangeException(nameof(endIndex));
    }

    private static int ArrayCount(nuint count) => count <= int.MaxValue
        ? (int)count : throw new InvalidOperationException("Read result exceeds .NET array size.");

    private static string DecodeJson(IntPtr result)
    {
        try
        {
            return Marshal.PtrToStringUTF8(result) ?? throw new InvalidOperationException("Storage returned empty JSON.");
        }
        finally
        {
            if (result != IntPtr.Zero) Native.Free(result);
        }
    }

    private static void Check(int status, IntPtr error)
    {
        if (status == 0) return;
        try
        {
            throw new InvalidOperationException(error == IntPtr.Zero
                ? "EEGDB storage operation failed."
                : Marshal.PtrToStringUTF8(error) ?? "EEGDB storage operation failed.");
        }
        finally
        {
            if (error != IntPtr.Zero) Native.Free(error);
        }
    }

    private static class Native
    {
        private const string Library = "eegdb-storage";

        [DllImport(Library, EntryPoint = "eegdb_storage_open", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int Open([MarshalAs(UnmanagedType.LPUTF8Str)] string path, out ulong handle, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_close", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int Close(ulong handle, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_create_study_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int CreateStudyJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string json, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_import_edf", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ImportEDF(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string path,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string attributesJson, out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_resume_edf_import", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ResumeEDFImport(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string resumeJobId,
            out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_list_edf_import_jobs", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ListEDFImportJobs(ulong handle, out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_cancel_edf_import", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int CancelEDFImport(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string resumeJobId,
            out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_export_edf_start", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ExportEDFStart(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string outputPath, out ulong exportId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_export_edf_poll", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ExportEDFPoll(ulong handle, ulong exportId, out IntPtr result, out int done, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_export_edf_status", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ExportEDFStatus(ulong handle, ulong exportId, out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_cancel_edf_export", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int CancelEDFExport(ulong handle, ulong exportId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_update_study_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int UpdateStudyJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string json, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_delete_study", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int DeleteStudy(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_get_study_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int GetStudyJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId, out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_list_studies_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ListStudiesJson(ulong handle, out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_append_events_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int AppendEventsJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string eventsJson, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_query_events_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int QueryEventsJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string filterJson, out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_query_study_signal_snapshot_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int QueryStudySignalSnapshot(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ulong startIndex, ulong endIndex, out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_query_study_signal_snapshot_start", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int QueryStudySignalSnapshotStart(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ulong startIndex, ulong endIndex, out ulong jobId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_query_study_signal_snapshot_poll", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int QueryStudySignalSnapshotPoll(ulong handle, ulong jobId, out IntPtr result, out int done, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_query_study_signal_snapshot_cancel", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int CancelSignalSnapshot(ulong handle, ulong jobId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_scan_quality_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ScanQualityJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string optionsJson, out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_scan_quality_start", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ScanQualityStart(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            [MarshalAs(UnmanagedType.LPUTF8Str)] string optionsJson, out ulong jobId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_scan_quality_poll", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ScanQualityPoll(ulong handle, ulong jobId, out IntPtr result, out int done, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_cancel_quality_scan", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int CancelQualityScan(ulong handle, ulong jobId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_query_quality_annotations_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int QueryQualityAnnotationsJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string filterJson,
            out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_query_quality_overview_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int QueryQualityOverviewJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string filterJson,
            out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_quality_summaries_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int QualitySummariesJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_quality_score_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int QualityScoreJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string filterJson,
            out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_add_quality_annotation_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int AddQualityAnnotationJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string annotationJson,
            out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_update_quality_annotation_json", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int UpdateQualityAnnotationJson(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string annotationJson,
            out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_delete_quality_annotation", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int DeleteQualityAnnotation(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            long annotationId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_write_int16", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int WriteInt16(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, short[] values, nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_write_float32", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int WriteFloat32(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, float[] values, nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_write_int24", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int WriteInt24(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, int[] values, nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_write_float64", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int WriteFloat64(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, double[] values, nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_write_int64", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int WriteInt64(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, long[] values, nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_read_int16", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadInt16(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, ulong endIndex, out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_read_float32", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadFloat32(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, ulong endIndex, out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_read_int24", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadInt24(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, ulong endIndex, out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_read_float64", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadFloat64(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, ulong endIndex, out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_read_int64", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int ReadInt64(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId,
            ushort channelId, ulong startIndex, ulong endIndex, out IntPtr values, out nuint count, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_flush", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int Flush(ulong handle, [MarshalAs(UnmanagedType.LPUTF8Str)] string studyId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_check_integrity", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int CheckIntegrity(ulong handle, int quick, out IntPtr result, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_check_integrity_start", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int CheckIntegrityStart(ulong handle, int quick, out ulong jobId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_check_integrity_poll", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int CheckIntegrityPoll(ulong handle, ulong jobId, out IntPtr result, out int done, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_cancel_integrity_check", CallingConvention = CallingConvention.Cdecl)]
        internal static extern int CancelIntegrityCheck(ulong handle, ulong jobId, out IntPtr error);

        [DllImport(Library, EntryPoint = "eegdb_storage_free", CallingConvention = CallingConvention.Cdecl)]
        internal static extern void Free(IntPtr value);
    }
}
