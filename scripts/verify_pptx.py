from pptx import Presentation
p = Presentation(r"C:\Users\saiku\Downloads\pipelock-main\OrgGuard_Project_Review_2.pptx")
print("Slides:", len(p.slides._sldIdLst))
print("Size:", p.slide_width, p.slide_height)
for i, slide in enumerate(p.slides):
    print(f"Slide {i+1}: {len(slide.shapes)} shapes")
