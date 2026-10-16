using System;
using System.Linq;
using System.Reflection;
using CUE4Parse.UE4.Versions;

Console.WriteLine("Checking EGame enum values...");
var fields = typeof(EGame).GetFields(BindingFlags.Public | BindingFlags.Static);
foreach (var f in fields)
{
    if (f.Name.Contains("Roco") || f.Name.Contains("Kingdom") || f.Name.Contains("NRC"))
        Console.WriteLine($"  Found: {f.Name} = {(int)f.GetValue(null)!}");
}

Console.WriteLine($"\nTotal EGame values: {fields.Length}");
Console.WriteLine($"First 20: {string.Join(", ", fields.Take(20).Select(f => f.Name))}");
