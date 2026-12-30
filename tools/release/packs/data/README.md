# Data the packs' recipes unpack

`juthoor-ar.tar.xz` is the `juthoor/` folder of the `lang.ar` pack (story 52.04, section 6a),
unpacked by [`recipes/lang.ar.sh`](../recipes/lang.ar.sh). It is dictionary data only: nothing in
it runs. The licences, credits and changes are in its `LICENCES.txt` and in the pack's
[`NOTICE`](../../../../pipeline/src/maktaba_pipeline/language_packs/ar/NOTICE).

| In it | What it is | From |
| --- | --- | --- |
| `morph/` | `core.json` (affixes and what may join what) and 210 stem files | the files of `page/data/morph/` in [Juthoor](https://github.com/Hamza-Labs-Core/juthoor) |
| `spoken.tsv` | letters, places, usual spelling, `1` if never to be suggested | Juthoor's spoken words, only those whose every source is CC BY-SA or CC0 |
| `misspellings.tsv` | a common misspelling and what it stands for | written by hand |
| `quran.txt` | words of the Quran the lexicon lacks | the bundled Tanzil text |

Repack a changed folder so the same files give the same bytes:

```sh
tar --sort=name --owner=0 --group=0 --numeric-owner --mode=u=rwX,go=rX --mtime=@0 --format=ustar \
  -cf - LICENCES.txt misspellings.tsv morph quran.txt spoken.tsv | xz -9e -T1 >juthoor-ar.tar.xz
```
