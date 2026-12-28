"""Export TinyCLIP, which is published as PyTorch weights only.

    .m3-vision/venv-torch/bin/python -P evaluation/vision/convert.py

Needs CPU builds of torch and transformers, for this step only. Weights are read
from a safetensors file, which cannot run code.
"""

from pathlib import Path

import torch
from torch import nn

MODELS = Path(__file__).resolve().parents[2] / ".m3-vision/models"


def export(module, example, path, inputs, outputs):
    module.eval()
    axes = {n: {0: "batch"} for n in inputs + outputs}
    torch.onnx.export(module, example, str(path), input_names=inputs, output_names=outputs, dynamic_axes=axes, opset_version=17, dynamo=False)
    print(path, path.stat().st_size)


def tinyclip():
    from transformers import CLIPModel

    folder = MODELS / "tinyclip-8m"
    m = CLIPModel.from_pretrained(folder, use_safetensors=True, attn_implementation="eager")

    class Image(nn.Module):
        def forward(self, x):
            return m.visual_projection(m.vision_model(pixel_values=x).pooler_output)

    class Text(nn.Module):
        def forward(self, x):
            return m.text_projection(m.text_model(input_ids=x).pooler_output)

    a, b = Image(), Text()
    a.m, b.m = m, m
    export(a, torch.zeros(2, 3, 224, 224), folder / "vision_model.onnx", ["pixel_values"], ["image_embeds"])
    export(b, torch.zeros(2, 77, dtype=torch.long), folder / "text_model.onnx", ["input_ids"], ["text_embeds"])
    print("scale", m.logit_scale.exp().item())


if __name__ == "__main__":
    tinyclip()
