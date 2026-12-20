"""Writes P72_Probe, the screen flow the Plan 72 observations run."""
import pathlib

def field(name, kind, text=None, dtype=None, extra="", required=None):
    out = f"<fields><name>{name}</name>"
    for c in extra.split("|") if extra.startswith("choice:") else []:
        out += f"<choiceReferences>{c.removeprefix('choice:')}</choiceReferences>"
    if dtype: out += f"<dataType>{dtype}</dataType>"
    if not extra.startswith("choice:"): out += extra if extra.startswith("<default") else ""
    if text: out += f"<fieldText>{text}</fieldText>"
    out += f"<fieldType>{kind}</fieldType>"
    if extra.startswith("<help"): out += extra
    if required is not None: out += f"<isRequired>{str(required).lower()}</isRequired>"
    if dtype == "Number": out += "<scale>2</scale>"
    if extra.startswith("<valid") or extra.startswith("<visib"): out += extra
    return out + "</fields>"

def screen(name, label, fields, target=None, back=True, finish=True, pause=True, x=0):
    c = f"<connector><targetReference>{target}</targetReference></connector>" if target else ""
    return (f"<screens><name>{name}</name><label>{label}</label><locationX>{x}</locationX><locationY>0</locationY>"
            f"<allowBack>{str(back).lower()}</allowBack><allowFinish>{str(finish).lower()}</allowFinish><allowPause>{str(pause).lower()}</allowPause>"
            f"{c}{''.join(fields)}<pausedText>P72 paused text</pausedText><showFooter>true</showFooter><showHeader>true</showHeader></screens>")

def choice(name, text):
    return f"<choices><name>{name}</name><choiceText>{text}</choiceText><dataType>String</dataType><value><stringValue>{text} value</stringValue></value></choices>"

def var(name, dtype="String", inp=False, out=False):
    return f"<variables><name>{name}</name><dataType>{dtype}</dataType><isCollection>false</isCollection><isInput>{str(inp).lower()}</isInput><isOutput>{str(out).lower()}</isOutput></variables>"

CHOICES = "choice:Red|choice:Blue"
validation = ("<validationRule><errorMessage>P72 number must be under 10</errorMessage>"
              "<formulaExpression>{!Num} &lt; 10</formulaExpression></validationRule>")
visible = ("<visibilityRule><conditionLogic>and</conditionLogic><conditions><leftValueReference>Check</leftValueReference>"
           "<operator>EqualTo</operator><rightValue><booleanValue>true</booleanValue></rightValue></conditions></visibilityRule>")
xml = '<?xml version="1.0" encoding="UTF-8"?>\n<Flow xmlns="http://soap.sforce.com/2006/04/metadata">' + "".join([
    "<apiVersion>66.0</apiVersion>",
    choice("Blue", "Blue"), choice("Red", "Red"),
    "<decisions><name>Visited</name><label>Visited</label><locationX>0</locationX><locationY>0</locationY>"
    "<defaultConnectorLabel>Other</defaultConnectorLabel><defaultConnector><targetReference>S3</targetReference></defaultConnector>"
    "<rules><name>Was</name><conditionLogic>and</conditionLogic><conditions><leftValueReference>S2</leftValueReference>"
    "<operator>WasVisited</operator><rightValue><booleanValue>true</booleanValue></rightValue></conditions>"
    "<connector><targetReference>S3</targetReference></connector><label>Was</label></rules></decisions>",
    "<interviewLabel>P72 Probe {!$Flow.CurrentDateTime}</interviewLabel>",
    "<label>P72 Probe</label><processType>Flow</processType>",
    "<recordCreates><name>Make</name><label>Make</label><locationX>0</locationX><locationY>0</locationY>"
    "<connector><targetReference>S2</targetReference></connector>"
    "<inputAssignments><field>Name</field><value><elementReference>Txt</elementReference></value></inputAssignments>"
    "<object>Account</object><storeOutputAutomatically>true</storeOutputAutomatically></recordCreates>",
    screen("S1", "First screen", [
        field("Intro", "DisplayText", "&lt;p&gt;Record: {!recordId}&lt;/p&gt;"),
        field("Txt", "InputField", "Text", "String", required=True),
        field("Num", "InputField", "Number", "Number", validation, False),
        field("Day", "InputField", "Date", "Date", required=False),
        field("At", "InputField", "Date time", "DateTime", required=False),
        field("Check", "InputField", "Check", "Boolean", required=True),
        field("Hidden", "InputField", "Shown when checked", "String", visible, True),
        field("Area", "LargeTextArea", "Long text", None, "<helpText>P72 help</helpText>", False),
        field("Pick", "DropdownBox", "Pick", "String", CHOICES, False),
        field("Radio", "RadioButtons", "Radio", "String", CHOICES, False),
        field("Multi", "MultiSelectCheckboxes", "Multi", "String", CHOICES, False),
    ], "Make", back=False),
    screen("S2", "Second screen", [
        field("Echo", "DisplayText", "&lt;p&gt;Made {!Make} txt={!Txt} num={!Num} day={!Day} at={!At} check={!Check} hidden={!Hidden} pick={!Pick} radio={!Radio} multi={!Multi}&lt;/p&gt;"),
        field("Second", "InputField", "Second text", "String", required=False),
    ], "Visited"),
    screen("S3", "Last screen", [field("End", "DisplayText", "&lt;p&gt;second={!Second}&lt;/p&gt;")], back=True, pause=False),
    "<start><locationX>0</locationX><locationY>0</locationY><connector><targetReference>S1</targetReference></connector></start>",
    "<status>Draft</status>",
    var("recordId", inp=True),
]) + "</Flow>\n"
out = pathlib.Path(__file__).parents[1] / "force-app/main/default/flows/P72_Probe.flow-meta.xml"
out.write_text(xml)
