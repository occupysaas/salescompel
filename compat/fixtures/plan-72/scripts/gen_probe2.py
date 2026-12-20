"""Version 2 of P72_Probe: standard components, record choices, defaults, and a create that can fail."""
import pathlib
import gen_probe as g

def ref(name, value): return f"<inputParameters><name>{name}</name><value>{value}</value></inputParameters>"
s = lambda v: f"<stringValue>{v}</stringValue>"
def comp(name, ext, *params, required=False):
    return (f"<fields><name>{name}</name><extensionName>flowruntime:{ext}</extensionName><fieldType>ComponentInstance</fieldType>"
            f"{''.join(params)}<inputsOnNextNavToAssocScrn>UseStoredValues</inputsOnNextNavToAssocScrn>"
            f"<isRequired>true</isRequired><storeOutputAutomatically>true</storeOutputAutomatically></fields>")
def default(value): return f"<defaultValue>{value}</defaultValue>"
xml = '<?xml version="1.0" encoding="UTF-8"?>\n<Flow xmlns="http://soap.sforce.com/2006/04/metadata">' + "".join([
    "<apiVersion>66.0</apiVersion>",
    "<dynamicChoiceSets><name>Accts</name><dataType>String</dataType><displayField>Name</displayField>"
    "<filterLogic>and</filterLogic><filters><field>Name</field><operator>StartsWith</operator><value><stringValue>P72</stringValue></value></filters>"
    "<limit>3</limit><object>Account</object><sortField>Name</sortField><sortOrder>Asc</sortOrder><valueField>Id</valueField></dynamicChoiceSets>",
    "<dynamicChoiceSets><name>Industries</name><dataType>Picklist</dataType><displayField xsi:nil=\"true\" xmlns:xsi=\"http://www.w3.org/2001/XMLSchema-instance\"/>"
    "<object xsi:nil=\"true\" xmlns:xsi=\"http://www.w3.org/2001/XMLSchema-instance\"/><picklistField>Industry</picklistField><picklistObject>Account</picklistObject></dynamicChoiceSets>",
    "<interviewLabel>P72 Probe {!$Flow.CurrentDateTime}</interviewLabel><label>P72 Probe</label><processType>Flow</processType>",
    "<recordCreates><name>Make</name><label>Make</label><locationX>0</locationX><locationY>0</locationY>"
    "<connector><targetReference>S2</targetReference></connector>"
    "<inputAssignments><field>Name</field><value><elementReference>Area</elementReference></value></inputAssignments>"
    "<object>Account</object><storeOutputAutomatically>true</storeOutputAutomatically></recordCreates>",
    g.screen("S1", "First screen", [
        g.field("Txt", "InputField", "Text", "String", default(s("from default")), True),
        g.field("Area", "LargeTextArea", "Name for account", None, "", False),
        g.field("Secret", "PasswordField", "Password", None, "", False),
        g.field("RecPick", "DropdownBox", "Record choice", "String", "choice:Accts", False),
        g.field("Ind", "DropdownBox", "Industry", "String", "choice:Industries", False),
        comp("Look", "lookup", ref("fieldApiName", s("AccountId")), ref("label", s("Lookup account")), ref("objectApiName", s("Contact"))),
        comp("Mail", "email", ref("label", s("Email"))),
        comp("Tel", "phone", ref("label", s("Phone"))),
        comp("Site", "url", ref("label", s("Website"))),
        comp("Tog", "toggle", ref("label", s("Toggle"))),
        comp("Who", "name", ref("label", s("Person"))),
    ], "Make", back=False),
    g.screen("S2", "Second screen", [
        g.field("Echo", "DisplayText", "&lt;p&gt;rec={!RecPick} ind={!Ind} look={!Look.recordId} mail={!Mail.value} tel={!Tel.value} site={!Site.value} tog={!Tog.value} who={!Who.firstName}&lt;/p&gt;"),
    ]),
    "<start><locationX>0</locationX><locationY>0</locationY><connector><targetReference>S1</targetReference></connector></start><status>Draft</status>",
    g.var("recordId", inp=True),
]) + "</Flow>\n"
g.out.write_text(xml)
