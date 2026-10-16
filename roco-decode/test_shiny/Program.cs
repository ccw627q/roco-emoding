using System;
using System.IO;
using System.Linq;
using CUE4Parse.FileProvider;
using CUE4Parse.UE4.Versions;
using CUE4Parse.GameTypes.RocoKingdomWorld.Encryption.Aes;

class Program
{
    static void Main(string[] args)
    {
        var pakDir = args[0];
        var aesKey = args[1];
        var searchKeyword = args[2];
        
        var provider = new DefaultFileProvider(pakDir, SearchOption.TopDirectoryOnly, false, new VersionContainer(EGame.GAME_RocoKingdomWorld));
        provider.CustomEncryption = RocoKingdomWorldAes.RocoKingdomWorldDecrypt;
        provider.Initialize();
        provider.SubmitKey(new CUE4Parse.Encryption.Aes.FAesKey(aesKey));
        
        var allFiles = provider.Files.Keys.ToList();
        Console.WriteLine($"Total files: {allFiles.Count}");
        
        // 搜索包含关键词的文件
        var matches = allFiles.Where(f => f.IndexOf(searchKeyword, StringComparison.OrdinalIgnoreCase) >= 0).ToList();
        Console.WriteLine($"\nMatches for '{searchKeyword}': {matches.Count}");
        foreach (var m in matches.Take(30))
        {
            Console.WriteLine($"  {m}");
        }
    }
}
