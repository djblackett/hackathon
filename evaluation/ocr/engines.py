"""Recognition engines behind one function: picture in, positioned lines out.

    recognise(im) -> [{text, box, conf}]    conf is 0-1 on the engine's own scale

Everything runs offline on one thread per process, so that throughput can be
scaled with processes. Tools and models live in the ignored .m3-ocr/ folder.
"""

import csv
import io
import os
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2] / ".m3-ocr"
models = None  # a folder of .onnx files; worker.py can set it
TESSERACT = ROOT / "tools/linux/bin/tesseract"


def read_tsv(data):
    out = []
    for r in csv.DictReader(io.StringIO(data.decode("utf-8", "replace")), delimiter="\t", quoting=csv.QUOTE_NONE):
        if r["level"] == "5" and r["text"].strip():
            x, y, w, h = (int(r[k]) for k in ("left", "top", "width", "height"))
            out.append(dict(text=r["text"], box=[x, y, x + w, y + h], conf=float(r["conf"]) / 100, line=(r["block_num"], r["par_num"], r["line_num"])))
    return out


def tesseract(lang="eng+fra", psm=3, data="tessdata", extra=()):
    env = dict(PATH="/usr/bin", OMP_THREAD_LIMIT="1", TESSDATA_PREFIX=str(ROOT / data), LANG="C")

    def run(im):
        b = io.BytesIO()
        im.convert("L").save(b, "PPM")
        p = subprocess.run([TESSERACT, "stdin", "stdout", "-l", lang, "--psm", str(psm), "-c", "tessedit_create_tsv=1", *extra], input=b.getvalue(), capture_output=True, env=env, timeout=120)
        return read_tsv(p.stdout)

    return run


def rapid(det="PP-OCRv6_det_small", rec="PP-OCRv6_rec_small", version="PP-OCRv6", kind="small", lang="ch", cls=True, gpu=False, **options):
    import logging

    from rapidocr import LangRec, ModelType, OCRVersion, RapidOCR

    logging.disable(logging.WARNING)
    if gpu:
        import onnxruntime

        onnxruntime.preload_dlls()  # from the nvidia packages, not the system
    m = models or ROOT / "models"
    if not m.is_dir():
        import rapidocr

        m = Path(rapidocr.__file__).parent / "models"  # small and cls ship inside the package
    for n in (det, rec, "ch_ppocr_mobile_v2.0_cls_mobile"):
        if not (m / (n + ".onnx")).is_file():  # otherwise the library would download it
            raise FileNotFoundError(n + ".onnx")
    engine = RapidOCR(params={
        "Global.log_level": "critical", "Global.use_cls": cls,
        "EngineConfig.onnxruntime.intra_op_num_threads": int(os.environ.get("OCR_THREADS", 1)), "EngineConfig.onnxruntime.inter_op_num_threads": 1,
        "EngineConfig.onnxruntime.use_cuda": gpu,
        "Det.model_path": str(m / (det + ".onnx")), "Rec.model_path": str(m / (rec + ".onnx")), "Cls.model_path": str(m / "ch_ppocr_mobile_v2.0_cls_mobile.onnx"),
        "Det.ocr_version": OCRVersion("PP-OCRv5" if "v5" in det else version), "Det.model_type": ModelType("mobile" if "v5" in det else kind),
        "Rec.ocr_version": OCRVersion(version), "Rec.model_type": ModelType(kind), "Rec.lang_type": LangRec(lang), **options})

    def run(im):
        import numpy as np

        r = engine(np.asarray(im.convert("RGB"))[:, :, ::-1])
        if gpu and "CUDAExecutionProvider" not in engine.text_det.session.session.get_providers():
            raise RuntimeError("CUDA is not in use")
        if r.boxes is None:
            return []
        return [dict(text=t, conf=float(s), box=[int(b[:, 0].min()), int(b[:, 1].min()), int(b[:, 0].max()), int(b[:, 1].max())]) for b, t, s in zip(r.boxes, r.txts, r.scores)]

    return run


ENGINES = {
    "tesseract": lambda: tesseract(),
    "tesseract-eng": lambda: tesseract("eng"),
    "tesseract-best": lambda: tesseract(data="tessdata-best"),
    "tesseract-sparse": lambda: tesseract(psm=11),
    "tesseract-osd": lambda: tesseract(psm=1),
    "tesseract-tiled": lambda: tesseract(extra=("-c", "thresholding_method=1")),
    "tesseract-sauvola": lambda: tesseract(extra=("-c", "thresholding_method=2")),
    "ppocr6-small": lambda: rapid(),
    "ppocr6-small-gpu": lambda: rapid(gpu=True),
    "ppocr6-tiny": lambda: rapid("PP-OCRv6_det_tiny", "PP-OCRv6_rec_tiny", kind="tiny"),
    "ppocr5-latin": lambda: rapid("det_v5", "latin_v5", "PP-OCRv5", "mobile", "latin"),
}
